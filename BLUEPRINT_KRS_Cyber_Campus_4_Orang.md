# Cyber Campus UNAIR — UAS Backend Programming
## Base prompt implementasi dan pembagian kerja 4 orang

**Status:** spesifikasi usulan tim v2.0 (tim empat anggota), bukan dokumentasi resmi Cyber Campus UNAIR. Kasus UAS menyamarkan universitas; seluruh data, akun, aturan fakultas dan konfigurasi prototipe adalah sintetis. DILARANG mengakses, memindai, menguji beban, atau mencoba endpoint sistem akademik nyata. Makalah analisis 8–15 halaman A4 (di luar pustaka/lampiran) adalah tugas wajib; prototipe lokal dan hasil pengujian hanya penguat opsional. Tidak ada fitur Mentora. Jangan mengarang hasil uji. Nama anggota belum tersedia: gunakan Orang 1–4. 

## 1. Target dan ruang lingkup

Judul makalah: **Analisis dan Rancangan Stabilisasi Modul KRS Cyber Campus melalui Pemrosesan Asinkron, Pengendalian Konkurensi, dan Isolasi Beban Antar Fakultas**. Buktikan dengan prototipe backend-only: refresh tidak membebani database terus-menerus; submit multi-perangkat tidak menggandakan KRS; kuota tidak terlampaui; aturan fakultas terisolasi; job dapat dipulihkan; status dapat dibaca mahasiswa. Tidak perlu frontend, pembayaran, SSO nyata, admin CRUD lengkap, KRS lintas fakultas, perubahan KRS, drop/add, email, atau migrasi Oracle nyata. Satu pengajuan berisi beberapa kelas, semua berhasil atau semua ditolak. Satu pengajuan aktif per mahasiswa per periode; setelah penolakan bisnis, mahasiswa boleh memilih ulang. Setelah sukses tidak bisa submit ulang dalam periode prototipe. Tidak ada pemindahan kelas otomatis.

### Fakta UAS dan asumsi
- Fakta kasus: 7.000 mahasiswa berpotensi berebut selama 15 menit awal; semester lalu downtime 50 menit; delapan web server, satu Oracle read/write; PHP 7 + Smarty tidak bisa dinaikkan; modul magang Yii2 berjalan bersamaan. Dugaan locking ActiveRecord, bug aturan fakultas, database bottleneck belum terbukti.
- Asumsi prototipe: fakultas A–D, masing-masing 1.750 akun; satu periode; kelas sintetis 30 kursi, 3 SKS per kelas, maksimal 8 kelas per submit; aturan A/B/C/D masing-masing 24/21/18/24 SKS (bukan aturan resmi). Semua kelas dalam fakultas sendiri; mata kuliah alternatif tidak boleh dipilih bersama. Waktu jadwal berbentuk slot integer. Jam buka/tutup ditentukan seed dan UTC.
- Beban model: 7.000 × (1 login + 10 baca katalog + 2 submit + 5 polling)/900 = 140 request/detik rata-rata, 126.000 request total. Asumsi 40% volume dalam 60 detik pertama = 840 rps; submit 14.000 percobaan total, sekitar 93 rps pada menit pertama jika proporsi sama. Ini bukan data produksi. Skenario tambahan 2× burst = 1.680 rps; jalankan bertahap sesuai laptop, laporkan batas aktual. 

## 2. Arsitektur dan tech stack yang disepakati sebagai usulan

Go 1.23+ (pin satu versi di go.mod), net/http, pgx/v5, PostgreSQL 16, Redis 7 (cache dan rate limit), RabbitMQ 4 (amqp091-go), Docker Compose, k6, Go testing, GitHub Actions. Layanan api, relay, worker-a/b/c/d (satu image, FACULTY berbeda), postgres, redis, rabbitmq. Nginx opsional di produksi, tidak wajib prototipe. API hanya bind host 127.0.0.1:8080. Database/broker tidak dipublikasikan ke host kecuali kebutuhan lokal eksplisit. PostgreSQL adalah simulasi penyimpanan KRS terpisah, bukan pengganti Oracle langsung. PHP 7/Smarty tetap UI pada usulan produksi; adapter internal meneruskan identitas tepercaya ke Go; sistem identitas asli di luar prototipe. Oracle tetap authoritative sampai cutover terverifikasi. Tidak ada dual-write tanpa mekanisme konsistensi.

```mermaid
flowchart LR
 M[Mahasiswa] --> L[8 web server PHP 7 / Smarty]
 L --> O[(Oracle read/write tunggal)]
 I[Modul magang Yii2] --> O
```
```mermaid
flowchart LR
 M[UI legacy / client lokal] --> A[Go KRS API]
 A --> R[(Redis cache dan limit)]
 A --> P[(DB KRS: submissions + outbox)]
 P --> E[Relay]
 E --> Q[RabbitMQ antrean A B C D]
 Q --> W[Worker terisolasi per fakultas]
 W --> P
 A --> P
 I[Magang Yii2] --> O[(Oracle legacy)]
```
Diagram kedua adalah target pemisahan; jangka pendek gunakan adapter dan transaksi Oracle jika memungkinkan, bukan langsung memindah data akademik.

## 3. Kontrak API (bekukan bersama sebelum push 1)

Base `/api/v1`, JSON, token Bearer kecuali login dan health. JWT HS256 15 menit, subject student_id, faculty diperiksa dari DB untuk submit, secret minimal 32 karakter, bcrypt untuk login sintetis. Tidak ada registrasi. Waktu ISO 8601 UTC; ID string/UUID (kelas dan mahasiswa seed dapat berupa string). Request ID pada semua respons. Body max 32 KiB, query parameterized, log tidak memuat token/password. Header `Idempotency-Key` wajib pada submit (UUID). Rate limit Redis atomik: login 10/IP/menit (simulasi; NAT kampus perlu kebijakan lain), katalog 12/akun/menit, submit 6/akun/menit, polling 30/akun/menit. Limit dihitung per endpoint; retry setelah 429 dengan Retry-After. Cache katalog per fakultas TTL 15 detik; kuota hanya indikatif, tidak menjadi sumber kebenaran. Redis mati: katalog fallback dibatasi pool/semaphore; submit/login fail closed 503 jika limiter tidak tersedia; status baca tetap dengan batas lokal. Polling setiap 3–5 detik dengan jitter, berhenti terminal.

| Method | Path | Input | Sukses | Galat |
|---|---|---|---|---|
| GET | /health/live | - | 200 | - |
| GET | /health/ready | - | 200 | 503 jika DB/Redis gagal; broker degraded dilaporkan terpisah |
| POST | /auth/login | student_id,password | 200 token, expires_in | 401,429,503 |
| GET | /periods/current | token | 200 id,opens_at,closes_at | 404,401 |
| GET | /classes | period_id | 200 daftar kelas fakultas, quota, remaining_estimate, as_of | 401,422,429,503 |
| POST | /submissions | period_id,class_ids[]; Idempotency-Key | 202 pengajuan baru/ulang masih pending; 200 replay terminal | 400,401,409,422,429,503 |
| GET | /submissions/{id} | token pemilik | 200 status | 401,404,429,503 |
| GET | /krs/me | period_id | 200 daftar KRS committed | 401,422,503 |

```json
{"period_id":"2026-ganjil-demo","class_ids":["A-001","A-002"]}
```
```json
{"data":{"id":"<uuid>","status":"QUEUED","reason":null,"status_url":"/api/v1/submissions/<uuid>"},"request_id":"<uuid>"}
```
```json
{"error":{"code":"ACTIVE_SUBMISSION","message":"Masih ada pengajuan aktif","submission_id":"<uuid>"},"request_id":"<uuid>"}
```
Status QUEUED (durable di DB, belum tentu terbit ke broker), SUCCESS, REJECTED, FAILED (retry habis); jangan tampilkan PROCESSING jika tidak menyimpannya. HTTP 202 bukan bukti mendapat kursi. REJECTED reason: CLASS_FULL, RULE_VIOLATION, CLASS_NOT_FOUND, SCHEDULE_CONFLICT, DUPLICATE_COURSE. FAILED reason: RETRY_EXHAUSTED. HTTP error: INVALID_JSON 400; UNAUTHORIZED 401; NOT_FOUND 404 (termasuk bukan pemilik); IDEMPOTENCY_CONFLICT, ACTIVE_SUBMISSION, ALREADY_REGISTERED, PERIOD_CLOSED 409; VALIDATION_FAILED 422; RATE_LIMITED 429; SERVICE_UNAVAILABLE/QUEUE_BUSY 503. Replay key sama + hash sama mengembalikan ID/status lama, bahkan setelah periode tutup; key sama payload berbeda 409. Hash atas period + sorted unique class_ids; duplikasi ID input ditolak 422. Auth dan validasi bentuk lebih dulu. Kunci yang berbeda dengan payload sama selama pending tidak membuat job baru (409 berisi ID aktif). 

## 4. Skema data dan invariants

| Tabel | Kolom inti / constraint |
|---|---|
| faculties | id PK, name |
| students | id PK, faculty_id FK, password_hash |
| periods | id PK, opens_at, closes_at; CHECK opens_at < closes_at |
| faculty_rules | faculty_id, period_id PK gabungan, max_credits CHECK >0, version >0 |
| classes | id PK, period_id FK, faculty_id FK, course_code, credits >0, slot, quota >=0, enrolled_count >=0 AND <=quota; UNIQUE(id,period_id) |
| submissions | id UUID PK, student_id FK, period_id FK, faculty_id FK, idem_key UUID, payload_hash, class_ids JSONB, rule_version, status CHECK, reason, created_at, finished_at; UNIQUE(student_id,idem_key) |
| enrollments | student_id,period_id,class_id,course_code,submission_id FK; PK(student_id,period_id,class_id), UNIQUE(student_id,period_id,course_code), FK(class_id,period_id) ke classes |
| outbox | id UUID PK, submission_id UNIQUE FK, faculty_id FK, created_at, published_at nullable |

Indeks parsial `CREATE UNIQUE INDEX one_active ON submissions(student_id,period_id) WHERE status='QUEUED';` dan `one_success` dengan status SUCCESS. Indeks outbox unpublished; indeks kelas period/faculty, submission student/period. `enrolled_count = COUNT(enrollments)` per kelas; semua writer melalui worker, tidak ada CRUD kuota. Rule row dibekukan selama periode (tidak ada endpoint edit), snapshot rule_version disimpan. Seed dev terpisah, akun `demo0001` dst dengan password dev yang di-hash, jangan gunakan NIM nyata. Reset data hanya DB demo. Migrasi 001 schema, 002 indexes, seed via cmd/seed. Setelah merge jangan ubah migrasi terpakai; tambah migrasi berikutnya.

## 5. Urutan transaksi submit dan worker

### API submit
1. Validasi token, body, UUID, array 1–8, tanpa duplikat; canonical hash. Rate limit.
2. BEGIN; lock student row `SELECT ... FOR UPDATE` agar satu mahasiswa serial. Cek replay idem_key sebelum periode; jika beda hash -> 409. 
3. Cek periode terbuka (server UTC), belum ada SUCCESS/QUEUED; faculty dan rule dari DB, bukan body. Batasi backlog: gate per fakultas menggunakan row fakultas lock selama transaksi admission; hitung QUEUED fakultas, maksimum 1.750 (asumsi), global maksimum 7.000. Jika penuh 503 Retry-After. Gate ini menambah contention: ukur, jangan klaim scalable tanpa bukti.
4. INSERT submission QUEUED dan outbox dalam transaksi sama; COMMIT lalu 202. Jika DB gagal, rollback dan 503. Jika respons hilang setelah commit, retry key yang sama. Tidak publish langsung dari handler.

### Relay dan worker
Relay per 500 ms ambil batch maksimal 50 outbox belum published dengan `FOR UPDATE SKIP LOCKED`; publish persistent message `{submission_id,faculty_id}` ke durable queue `krs.A` dst, mandatory routing dan publisher confirm; hanya mark published setelah confirm dan tidak returned. Timeout publish 2 detik; rollback jika gagal; duplikasi publish dibolehkan. Satu relay awal; jangan mengunci DB saat menunggu tanpa timeout. RabbitMQ menggunakan volume, durable queue, manual ack. Tidak menjamin exactly-once delivery. Retry sementara: worker mencoba maksimal 3 kali transaksi dengan backoff 100/300 ms; bila tetap gagal dan DB tersedia, tandai FAILED secara kondisional; bila DB tidak tersedia, pause consumer/requeue dengan backoff 5 detik dan jangan ACK. Setelah pemulihan, rekonsiliasi pengajuan QUEUED yang terbit lama (misal >120 detik) dengan reset published_at secara terbatas; duplikasi aman. Operasional produksi membutuhkan retry budget persisten, DLQ dan alarm; prototipe tidak mengklaim jaminan batas retry lintas restart. Pesan rusak masuk DLQ `krs.dead` (konfigurasi DLX), log dan rekonsiliasi.

Worker per fakultas 2 goroutine/channel, prefetch 2 total per worker (atur sesuai channel), DB pool 4 per worker, API pool 12, relay pool 2. Total awal 30 koneksi maksimum aplikasi (12+4×4+2), tidak termasuk admin/monitoring. Jangan menaikkan tanpa ukur DB. Algoritme:
1. BEGIN; baca submission untuk identitas, lock student row dulu, kemudian submission `FOR UPDATE`, periksa faculty dan status. Bila terminal, commit tanpa perubahan, ACK. Pesan salah routing jangan ubah row; DLQ dan alarm.
2. Ambil aturan faculty+period+version; jika tidak cocok, gagal terkontrol. Ambil seluruh kelas terurut id dan lock `FOR UPDATE`; semua class harus cocok fakultas/periode; cek kelas aktif dalam seed, SKS total, course_code unik, slot unik. Tidak ada pemeriksaan prasyarat nyata.
3. Jika bisnis tidak valid atau kuota kurang, set REJECTED + reason, COMMIT, ACK. Jika valid, untuk setiap kelas jalankan `UPDATE classes SET enrolled_count=enrolled_count+1 WHERE id=$1 AND enrolled_count<quota`; wajib rows affected=1. INSERT enrollment masing-masing; set SUCCESS dan finished_at di transaksi yang sama. Jika update/insert gagal, rollback seluruh transaksi; ulang untuk transient (SQLSTATE 40001/40P01, koneksi sementara). Jangan menyisakan kuota sebagian. 
4. ACK hanya setelah commit terminal; crash sebelum commit -> rollback/redelivery; crash sesudah commit sebelum ACK -> terminal no-op/redelivery. Jika broker down, outbox tetap durable; jika DB down, API tidak memberi penerimaan palsu. Worker panic recovery harus rollback dan requeue dengan backoff, tidak membuat fakultas lain mati. Aturan gagal satu fakultas: hentikan consumer fakultas itu saja bila error sistemik, alarm, backlog dibatasi, fakultas lain tetap berjalan; shared DB masih common failure domain. 

```mermaid
sequenceDiagram
 participant M as Mahasiswa
 participant A as Go API
 participant D as DB KRS
 participant R as Relay
 participant Q as RabbitMQ
 participant W as Worker fakultas
 M->>A: POST /submissions + idem key
 A->>D: TX lock student, submission + outbox
 D-->>A: commit
 A-->>M: 202 + submission ID
 R->>D: ambil outbox
 R->>Q: publish durable + confirm
 Q-->>R: confirm
 R->>D: mark published
 Q->>W: deliver
 W->>D: TX lock student, submission, kelas terurut
 D-->>W: commit SUCCESS/REJECTED
 W->>Q: ACK
 M->>A: GET /submissions/id
 A->>D: cek pemilik + status
 A-->>M: status terminal atau QUEUED
```

## 6. Struktur repository dan file ownership

```
krs-cyber-campus/
  cmd/api/ cmd/relay/ cmd/worker/ cmd/seed/
  internal/config/ internal/db/ internal/auth/ internal/httpx/
  internal/catalog/ internal/admission/ internal/queue/ internal/rules/ internal/worker/
  migrations/ seed/ tests/integration/ tests/load/
  docs/analysis/ docs/architecture/ docs/evidence/ docs/contracts.md
  .github/workflows/ci.yml
  compose.yaml Dockerfile .env.example .gitignore .dockerignore go.mod go.sum README.md
```
### Kepemilikan dan beban kerja

Empat anggota, masing-masing tiga milestone dan target alokasi 25%. Kompleksitas tiap push berbeda: pengujian, analisis, review dan penulisan dibagi bersama, bukan hanya menghitung commit. Nama/NIM diisi tim. Push adalah tahapan, bukan branch.

| PIC | Fokus | Push | Tanggung jawab |
|---|---|---|---|
| Orang 1 | Fondasi dan integrasi | 01, 02, 10 | Kontrak, schema, seed, Docker, CI, health, wiring API/worker; D1 dan diagram/implementasi D6; bantu uji DB dan deployment. |
| Orang 2 | Akses, keamanan dan database legacy | 03, 04, 09 | JWT, middleware, katalog, cache, rate limit; D2 dan D5, biaya/alternatif Oracle pada D6; uji auth, Redis dan refresh. |
| Orang 3 | Submit asinkron dan dokumentasi akhir | 05, 07, 12 | Admission, idempotency, status, outbox, RabbitMQ relay; D3 dan sequence diagram; kompilasi makalah, uji broker/replay dan handover release. |
| Orang 4 | Aturan, kuota dan pengujian | 06, 08, 11 | Pure rules, worker, transaksi kuota, concurrency; D3 integritas, D4 dan D7; koordinasi load/fault test dengan bukti tiap anggota. |

Orang 1 menjaga migrations, compose, CI dan cmd/api/main.go; perubahan wiring oleh anggota lain hanya dengan koordinasi dan review Orang 1. Orang 2 memiliki internal/auth, internal/httpx dan internal/catalog; Orang 3 memiliki internal/admission, internal/queue, cmd/relay; Orang 4 memiliki internal/rules, internal/worker, cmd/worker dan tests/load. Setiap orang memiliki test modulnya sendiri. Orang 3 dan 4 meninjau schema terkait sebelum Push 02. Pada Push 11 Orang 4 mengoordinasikan, bukan mengerjakan semua tes: Orang 1 menguji DB/Compose; Orang 2 menguji auth/cache/Redis; Orang 3 menguji broker/outbox/replay; Orang 4 menguji kuota, isolasi, dan merangkum k6. Pada Push 12 semua menulis bagian sendiri; Orang 3 menyatukan, Orang 1 memeriksa release, Orang 2 memeriksa referensi, Orang 4 memeriksa bukti uji.

### Pembagian makalah dan target beban

| PIC | Coding & test | Analisis & penulisan | Review/integrasi | Total rencana |
|---|---|---|---|---|
| 1 | 15% | 7% | 3% | 25% |
| 2 | 12% | 10% | 3% | 25% |
| 3 | 13% | 9% | 3% | 25% |
| 4 | 16% | 6% | 3% | 25% |

Angka adalah porsi estimasi terhadap kerja tim, bukan jam terukur maupun nilai kontribusi aktual. Setiap mahasiswa tetap mengisi penilaian personal secara rahasia. Jika beban nyata tidak seimbang, redistribusikan bantuan tes/penulisan tanpa mengubah kontrak.

## 7. Git workflow — dua branch saja

Repository private `cyber-campus-krs`; hanya `main` (final) dan `develop` (Push 01–12). Orang 1 mengundang tiga collaborator. Tidak membuat feature branch. Kerjakan dan push berurutan; penulisan dan persiapan tes boleh paralel secara lokal, tetapi hanya satu PIC mengubah develop pada satu waktu. Reviewer memeriksa diff dan bukti sebelum push, lalu konfirmasi handover. PR hanya untuk release develop → main. Jangan push langsung ke main setelah bootstrap. Jangan force push, reset hard, atau commit secret.

```powershell
# Pastikan berada di folder project, BUKAN C:\Users\<nama>
Get-Location
git rev-parse --show-toplevel
# Jika repo sudah tersedia, clone ke folder project baru (sekali)
git clone <URL_REPO_PRIVATE>
cd cyber-campus-krs
# Pemilik repo saja, jika develop belum tersedia dan main sudah memiliki commit
git switch main
git switch -c develop
git push -u origin develop
# Anggota lain, setelah clone
git switch develop
git pull --ff-only origin develop
```

Jika repo belum memiliki commit, pemilik membuat README dan .gitignore di folder project yang benar, commit awal dan push main terlebih dahulu. Sebelum setiap milestone, pastikan working tree bersih, PIC sebelumnya sudah push dan review, lalu pull develop. Setelah pekerjaan, stage hanya file terkait (termasuk file baru), cek `git diff --cached`, commit dan push. Bila push ditolak karena develop berubah, jangan force: koordinasikan, fetch, merge origin/develop secara lokal, selesaikan konflik, tes ulang. `.env`, `.env.test`, token, dump, log mentah, data asli dan penilaian pribadi tidak di-commit. Handover wajib berisi SHA commit, perubahan, perintah tes, PASS/FAIL/NOT RUN dan batasan.

## 8. Urutan push — 12 milestone

| Push | PIC | Branch | Prasyarat teknis | Hasil | Reviewer |
|---|---|---|---|---|---|
| 01 | 1 | `develop` | - | Kontrak dan analisis awal | 3 |
| 02 | 1 | `develop` | 01 | Bootstrap Go dan Docker | 4 |
| 03 | 2 | `develop` | 02 | Login dan middleware | 1 |
| 04 | 2 | `develop` | 03 | Redis limiter + katalog | 3 |
| 05 | 3 | `develop` | 02,03 | Submit durable + status | 4 |
| 06 | 4 | `develop` | 02 | Aturan fakultas dan tes | 2 |
| 07 | 3 | `develop` | 05 | RabbitMQ + outbox relay | 1 |
| 08 | 4 | `develop` | 05,06,07 | Transaksi kuota dan worker | 3 |
| 09 | 2 | `develop` | 01 | Magang/Oracle dan rollout | 1 |
| 10 | 1 | `develop` | 04–08 | Integrasi Compose + API | 2 |
| 11 | 4 | `develop` | 10 | Load test dan fault injection | 1 |
| 12 | 3 | `develop` | 09,10,11 | Makalah dan release | 2 |

Semua push dipublikasikan berurutan 01–12 meski prasyarat teknis beberapa push lebih awal. Review dapat dilakukan melalui diff lokal atau commit, tanpa branch tambahan.

### Push 01 — Orang 1: Kontrak dan analisis awal

**Prasyarat:** -. **Branch:** `develop`. **Reviewer:** Orang 3.

**File:** README.md; docs/contracts.md; docs/analysis/01-current.md; .gitignore.

**Langkah:** Salin fakta UAS, pisahkan dugaan dan rencana pembuktian; sepakati endpoint, status, schema, ownership; undang collaborator.

**Pembagian rinci dan handover:** Tulis daftar fakta, dugaan, indikator pembuktian, dan kontrak; setiap anggota menyetujui schema/endpoint sebelum mulai.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] Dokumen kontrak lengkap.
- [ ] tidak ada URL sistem nyata.
- [ ] anggota 2–4 berhasil clone.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "docs(push-01): freeze KRS prototype contract"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 02 — Orang 1: Bootstrap Go dan Docker

**Prasyarat:** 01. **Branch:** `develop`. **Reviewer:** Orang 4.

**File:** go.mod; compose.yaml; Dockerfile; internal/config; internal/db; migrations/001_schema.sql; migrations/002_indexes.sql; cmd/api; cmd/seed; seed; .env.example; .github/workflows/ci.yml.

**Langkah:** Buat schema seluruh tabel bersama 3/4; env validation; pool; seed 7.000 akun sintetis; health live/ready; CI go test dan vet; compose localhost.

**Pembagian rinci dan handover:** Orang 2 memberi masukan auth schema; Orang 3 memeriksa outbox/idempotency; Orang 4 memeriksa constraint dan indeks. Jangan aktifkan worker yang belum dibuat.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] Compose config valid.
- [ ] migrasi dan seed berhasil.
- [ ] health live 200.
- [ ] ready 200 saat DB/Redis sehat.
- [ ] constraint menolak counter > quota.
- [ ] go test ./... lulus.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "feat(push-02): initialize local KRS infrastructure"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 03 — Orang 2: Login dan middleware

**Prasyarat:** 02. **Branch:** `develop`. **Reviewer:** Orang 1.

**File:** internal/auth; internal/httpx; cmd/api/main.go; tests/integration/auth_test.go.

**Langkah:** JWT HS256, bcrypt, generic 401, request ID, body limit, auth middleware; interface limiter untuk Push 04.

**Pembagian rinci dan handover:** Orang 2 juga bertanggung jawab regression auth setelah Push 04; koordinasikan perubahan wiring dengan Orang 1.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] Login valid 200.
- [ ] salah 401.
- [ ] token expired atau alg salah 401.
- [ ] tidak log password.
- [ ] endpoint protected menolak tanpa token.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "feat(push-03): add synthetic student authentication"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 04 — Orang 2: Redis limiter + katalog

**Prasyarat:** 03. **Branch:** `develop`. **Reviewer:** Orang 3.

**File:** internal/catalog; internal/httpx/ratelimit.go; internal/catalog/*_test.go; docs/analysis/02-access.md.

**Langkah:** GET current period/classes; TTL cache; limiter per akun; login limiter per IP; jitter polling recommendation; integrasi routing melalui Orang 1.

**Pembagian rinci dan handover:** Uji akun sama dari dua token, TTL dan fallback; tulis dampak terhadap fairness dan polling untuk makalah D2.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] Refresh berulang cache hit.
- [ ] akun sama dua token berbagi limit.
- [ ] 429 Retry-After.
- [ ] Redis down sesuai kontrak.
- [ ] katalog faculty lain tidak bocor.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "feat(push-04): control KRS access spikes"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 05 — Orang 3: Submit durable + status

**Prasyarat:** 02,03. **Branch:** `develop`. **Reviewer:** Orang 4.

**File:** internal/admission; tests/integration/admission_test.go; docs/architecture/submit-sequence.mmd.

**Langkah:** Validasi, lock student, replay key, gate backlog, submission/outbox TX, GET status owner, GET KRS committed; routing via Orang 1.

**Pembagian rinci dan handover:** Uji transaksi submission/outbox rollback dan replay sesudah tutup periode; dokumentasikan urutan keputusan.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] 20 request paralel akun sama/key sama -> satu row.
- [ ] key berbeda pending -> 409.
- [ ] key reuse payload beda -> 409.
- [ ] fault rollback tidak ada outbox.
- [ ] status orang lain 404.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "feat(push-05): persist idempotent KRS submissions"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 06 — Orang 4: Aturan fakultas dan tes

**Prasyarat:** 02. **Branch:** `develop`. **Reviewer:** Orang 2.

**File:** internal/rules; docs/analysis/04-faculty.md.

**Langkah:** Pure function validasi faculty, max credits, course, slot; versi rule; table-driven test semua fakultas; desain failure isolation.

**Pembagian rinci dan handover:** Siapkan fixture semua fakultas dan boundary SKS, tanpa menambah aturan resmi kampus.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] 24 SKS A diterima, 24 SKS C ditolak.
- [ ] konflik jadwal/mata kuliah ditolak.
- [ ] versi tidak cocok gagal terkontrol.
- [ ] test race lulus.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "feat(push-06): isolate faculty-specific rules"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 07 — Orang 3: RabbitMQ + outbox relay

**Prasyarat:** 05. **Branch:** `develop`. **Reviewer:** Orang 1.

**File:** cmd/relay; internal/queue; tests/integration/relay_test.go.

**Langkah:** Durable queues A–D, DLX/DLQ, mandatory publish + confirm, mark published; reconnect/backoff; reconciliation QUEUED lama.

**Pembagian rinci dan handover:** Simpan bukti broker outage/recovery dan confirm; serahkan format pesan ke Orang 4.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] Broker stop setelah submit -> outbox tidak published.
- [ ] start -> job terbit.
- [ ] publish duplikat mungkin, bukan hilang.
- [ ] unroutable tidak mark published.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "feat(push-07): deliver durable KRS jobs"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 08 — Orang 4: Transaksi kuota dan worker

**Prasyarat:** 05,06,07. **Branch:** `develop`. **Reviewer:** Orang 3.

**File:** cmd/worker; internal/worker; tests/integration/quota_test.go; tests/integration/worker_test.go.

**Langkah:** Lock student -> submission -> classes sorted; validate rules; atomic all-or-nothing; ack after commit, retry transient, faculty pools.

**Pembagian rinci dan handover:** Orang 3 membantu skenario duplicate delivery; Orang 1 membantu pemeriksaan constraint. Pastikan atomic multi-class.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] 50 akun kuota 10 -> 10 SUCCESS 40 REJECTED.
- [ ] duplicate delivery tidak tambah row.
- [ ] multi-class rollback.
- [ ] crash before/after commit.
- [ ] A fault B tetap berjalan.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "feat(push-08): enforce atomic KRS quota allocation"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 09 — Orang 2: Magang/Oracle dan rollout

**Prasyarat:** 01. **Branch:** `develop`. **Reviewer:** Orang 1.

**File:** docs/analysis/05-oracle.md; docs/architecture/current.mmd; docs/architecture/target.mmd; docs/analysis/06-rollout.md.

**Langkah:** Investigasi Yii2, fakta/dugaan, biaya alternatif, migrasi bertahap, rollback; tulis rujukan. Analisis dapat disiapkan lokal sejak Push 01; commit setelah Push 08.

**Pembagian rinci dan handover:** Orang 1 membantu diagram dan rollback; Orang 2 memimpin D5 dan perbandingan biaya. Tidak mengakses Oracle nyata.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] Setiap dugaan punya metric/alat/kriteria.
- [ ] tidak menguji produksi.
- [ ] alternatif Oracle keep/split/migrate dibandingkan.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "docs(push-09): analyze shared database and migration"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 10 — Orang 1: Integrasi Compose + API

**Prasyarat:** 04–08. **Branch:** `develop`. **Reviewer:** Orang 2.

**File:** compose.yaml; cmd/api/main.go; README.md; .github/workflows/ci.yml.

**Langkah:** Wiring auth/limiter/catalog/admission; enable relay dan 4 worker; health, shutdown; CI integration profile.

**Pembagian rinci dan handover:** Orang 2 memeriksa auth/cache, Orang 3 relay, Orang 4 worker; masing-masing memperbaiki modulnya jika integrasi gagal.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] Semua service berjalan.
- [ ] curl login -> classes -> submit -> status -> KRS.
- [ ] DB dan broker restart sesuai kontrak.
- [ ] go test -race ./... lulus.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "feat(push-10): integrate asynchronous KRS services"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 11 — Orang 4: Load test dan fault injection

**Prasyarat:** 10. **Branch:** `develop`. **Reviewer:** Orang 1.

**File:** tests/load; tests/integration; docs/evidence; docs/analysis/07-testing.md.

**Langkah:** k6 baseline sync simulasi vs async bila sempat; ramp 20/50/100 rps lalu burst sesuai hardware; 7.000 user seed; capture queue depth, p95, DB lock, error, recovery.

**Pembagian rinci dan handover:** Bagi skenario: Orang 1 DB/Compose T08; Orang 2 T07/T10/T12 auth; Orang 3 T02/T05/T06 dan replay; Orang 4 T01/T03/T04/T09/T11. Setiap orang menyerahkan bukti aktual. Orang 4 merangkum tanpa mengarang angka.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] Target hanya localhost.
- [ ] hasil mentah dan kondisi mesin ada.
- [ ] invariant zero overbooking/duplicate.
- [ ] status 429/409 bisnis dipisah dari 5xx.
- [ ] gagal target dilaporkan.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "test(push-11): measure KRS stability under peak load"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Push 12 — Orang 3: Makalah dan release

**Prasyarat:** 09,10,11. **Branch:** `develop`. **Reviewer:** Orang 2.

**File:** docs/analysis; docs/evidence; README.md; final/.

**Langkah:** Semua anggota serahkan bagian dan review; Orang 3 kompilasi 8–15 halaman; Orang 1 cek release; pisahkan penilaian pribadi.

**Pembagian rinci dan handover:** Orang 3 menyatukan makalah, Orang 1 ringkasan dan release, Orang 2 referensi dan analisis legacy, Orang 4 tabel hasil tes dan risiko. Semua cek nama/NIM, 8–15 halaman, tujuh tugas. Penilaian pribadi tidak dibagikan.

**check.md (jangan centang sebelum bukti tersedia):**
- [ ] Tujuh tugas terjawab, diagram current/target/sequence, asumsi, cost, rollback, hasil riil atau belum diuji.
- [ ] nama/NIM lengkap.
- [ ] review final selesai; tag dibuat setelah merge ke main.

```powershell
git switch develop
git pull --ff-only origin develop
# kerjakan file di atas; jalankan tes relevan
git status
git diff
git add <file-yang-dikerjakan>
git diff --cached
git commit -m "docs(push-12): finalize UAS analysis and evidence"
git push origin develop
```
Sebelum push, reviewer memeriksa diff dan bukti tes; setelah push, kirim SHA commit dan handover ke PIC berikutnya. Tidak membuat PR per milestone.

### Release akhir (setelah Push 12)

Orang 1 membuat Pull Request base `main`, compare `develop`; seluruh anggota review. Setelah merge, sinkronkan main dan buat tag `v1.0-uas`. Jika tes belum dijalankan, nyatakan keterbatasan; jangan mengklaim lulus. 

## 9. Eksekusi lokal dan bukti pengujian

```powershell
Copy-Item .env.example .env
# isi secret random lokal, password demo, DSN sesuai compose
 docker compose config --quiet
 docker compose up -d --build
 docker compose ps
 docker compose logs --tail 50 api relay worker-a
 go test ./...
 go vet ./...
 go test -race -shuffle=on -count=3 ./...
 go test -tags=integration -race -count=1 ./tests/integration/...
 curl.exe -i http://127.0.0.1:8080/api/v1/health/live
```
Go race detector di Windows membutuhkan toolchain C yang kompatibel; bila gagal karena environment, jalankan CI Linux dan laporkan. Integration test wajib menggunakan DB terpisah `krs_test` dengan guard nama DB dan host. Jangan reset DB tim tanpa izin. Contoh smoke (setelah implementasi):
```powershell
$base='http://127.0.0.1:8080/api/v1'
$body=@{student_id='demo0001';password=$env:DEMO_PASSWORD}|ConvertTo-Json
$login=Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' -Body $body
$headers=@{Authorization="Bearer $($login.data.access_token)"}
$classes=Invoke-RestMethod -Uri "$base/classes?period_id=2026-ganjil-demo" -Headers $headers
$headers['Idempotency-Key']=[guid]::NewGuid().ToString()
$body=@{period_id='2026-ganjil-demo';class_ids=@('A-001')}|ConvertTo-Json
$sub=Invoke-RestMethod -Method Post -Uri "$base/submissions" -Headers $headers -ContentType 'application/json' -Body $body
Invoke-RestMethod -Uri "$base/submissions/$($sub.data.id)" -Headers $headers
```

SQL invariant (jalankan hanya DB demo/test):
```sql
SELECT id FROM classes WHERE enrolled_count > quota OR enrolled_count < 0;
SELECT student_id,period_id,class_id,COUNT(*) FROM enrollments GROUP BY 1,2,3 HAVING COUNT(*)>1;
SELECT c.id,c.enrolled_count,COUNT(e.class_id) FROM classes c LEFT JOIN enrollments e ON e.class_id=c.id GROUP BY c.id,c.enrolled_count HAVING c.enrolled_count<>COUNT(e.class_id);
SELECT student_id,period_id,COUNT(*) FROM submissions WHERE status='SUCCESS' GROUP BY 1,2 HAVING COUNT(*)>1;
SELECT s.id FROM submissions s LEFT JOIN outbox o ON o.submission_id=s.id WHERE o.id IS NULL;
```
Semua query di atas harus nol baris. Tambahkan test jumlah kelas per SUCCESS sesuai payload, REJECTED/FAILED tidak punya enrollment; semua accepted ID akhirnya terminal atau tercatat backlog.

| Test | Skenario | Target |
|---|---|---|
| T01 | 50 akun, kuota 10, class sama | 10 sukses, 40 ditolak |
| T02 | 20 submit akun sama, key sama/beda | 1 pengajuan aktif, 1 outbox |
| T03 | 2 kelas, kedua penuh | tidak ada enrollment / counter berubah |
| T04 | rule A valid, C melebihi SKS | hasil sesuai aturan |
| T05 | broker mati sebelum publish | QUEUED tetap tersimpan; recover |
| T06 | crash worker setelah commit sebelum ACK | replay no-op |
| T07 | Redis mati | batas fallback, submit/login 503 |
| T08 | DB mati | 503, tidak ada penerimaan palsu |
| T09 | gangguan worker A | B/C/D tetap terproses saat DB sehat |
| T10 | refresh flood dan polling | cache, rate limit, p95 dicatat |
| T11 | 15 menit peak + recovery | target p95 submit ACK <500 ms; 5xx <1%; 95% accepted terminal <60 s, seluruh backlog selesai <5 menit setelah peak (target usulan, bukan hasil) |
| T12 | owner salah, malformed JWT, key conflict | 404/401/409 sesuai kontrak |

k6 harus menolak target selain localhost/127.0.0.1 (hardcode BASE_URL), jangan izinkan override host. Gunakan arrival-rate dan catat dropped_iterations, request per iteration, VU, hardware. Mulai dengan 20 rps smoke, 50–100 rps, lalu 140 rata-rata dan 840 burst bila mampu; 1.680 hanya stress opsional. Pisahkan traffic login/katalog/submit/status, gunakan token unik atau pre-auth untuk skenario selain login; bila pre-auth, nyatakan login tidak dihitung. Rate limit 429, business 409/422 tidak disamakan dengan server 5xx. Catat accepted throughput dan latency terminal, queue depth/oldest age, outbox age, DB pool wait, row lock wait, CPU/RAM, cache hit, retry, DLQ. Target acceptance tidak boleh dianggap lulus jika semua request ditolak 429. Simulasi fault `docker compose stop rabbitmq` / `start rabbitmq`, worker-a, redis, postgres satu per satu hanya di lab; catat recovery. 

## 10. Analisis wajib dan penulisan makalah

D1: alur login -> katalog -> refresh -> validasi fakultas -> transaksi synchronous Oracle -> response. Dugaan: pool exhaustion (wait/timeouts), lock Yii2 (blocking sessions + SQL/transaction duration), rule bug (error trace per faculty), refresh storm (access log rate/account), DB saturation (CPU/I/O/connection/wait). Bukti produksi hanya rencana investigasi oleh admin berwenang, bukan tugas mahasiswa. Menambah web server berpotensi menambah concurrency ke DB tunggal. 
D2: cache + limit per akun, idempotency, status polling jitter, tidak auto-refresh agresif; kebijakan jadwal bergelombang jika diperlukan. FIFO per fakultas hanya perkiraan; worker paralel dan retry dapat mengubah urutan, tidak mengklaim fairness absolut. Transparansi status dan timestamp; kuota final ditentukan commit. 
D3: sequence diagram dan kontrak di atas, atomisitas, retries, outbox, failure matrix.
D4: interface aturan pure function dan config/version frozen, queue/pool per fakultas; shared DB tetap risiko. Uji boundary SKS, jadwal, duplicate course, panic dan fault isolation sebelum buka.
D5: Yii2 ActiveRecord bukan otomatis penyebab lock; cek transaction scope, query plan, indeks, N+1, batch, commit, FK dan blocking chain; V$SESSION/V$SQL, DBMS_XPLAN oleh DBA berwenang sesuai entitlement; AWR/ASH hanya bila lisensi mengizinkan. Pisahkan pool/budget/schedule; long term domain DB terpisah. Oracle tanpa dukungan: tidak diasumsikan gratis, cek kontrak/lisensi, backup/restore dan security risk; PostgreSQL open source mengurangi license fee bukan biaya migrasi, training, operasi/HA. 
D6: pendek sebelum KRS berikutnya: telemetry, query fix, bounded pool, rate limit/cache, stagger, pilot queue bila lolos; pertahankan Oracle writer tunggal. Menengah: adapter Go + outbox/worker, isolasi faculty, shadow read, dry run; cutover per scope setelah reconcile, jangan dual write. Panjang: evaluasi migrasi PostgreSQL/domain magang, CDC bila tersedia/legal, backup restore, failover drill. Rollback: tutup intake, drain/rekonsiliasi accepted jobs, tetapkan sumber kebenaran, kembalikan route legacy hanya setelah verifikasi tidak ada double writer; untuk migrasi balik perlu replay perubahan terverifikasi. Biaya ilustrasi rupiah: 2 engineer × 10 hari × Rp750.000 = Rp15 juta untuk tahap pendek; 3 × 20 × Rp750.000 = Rp45 juta tahap menengah; 4 × 40 × Rp750.000 = Rp120 juta tahap panjang; belum termasuk infra, lisensi, pajak, support; bukan penawaran aktual. Gunakan kapasitas sementara untuk peak, jangan overprovision sepanjang semester. Queue menyerap burst, bukan menambah DB write throughput.
D7: estimasi 140/840 rps dan skenario di atas; indikator integritas wajib nol pelanggaran; latensi, throughput, backlog, error, recovery, observability; jangan menyamakan laptop dengan produksi.

Format makalah 8–15 halaman: ringkasan eksekutif ≤1 (Orang 1); kondisi & akar masalah 2 (1); rancangan solusi D2–D5 4–5 (2,3,4); arsitektur dan implementasi 2–3 (1,2); pengujian 1–2 (4 dengan bukti tim); risiko/kesimpulan 1 (semua); pustaka/lampiran di luar hitungan. Rubrik D dan G di soal tidak konsisten (D mencantumkan tujuh bobot, G menggabung/mengubah beberapa); jawab semua D tanpa menghilangkan D5, konfirmasi bobot ke dosen bila diperlukan. Tugas submit: satu makalah per kelompok oleh perwakilan; setiap mahasiswa submit penilaian persentase pribadi secara terpisah. Batas tanggal dan format file akhir makalah tidak tertulis pada instruksi yang diberikan; cek HEBAT/dosen. 

## 11. Sprint cepat (relatif, bukan tanggal resmi)
Hari 1: P01–P03 (Orang 1 lalu 2); Orang 3/4 siapkan desain dan tes lokal. Hari 2: P04–P06 berurutan (2,3,4). Hari 3: P07–P09 (3,4,2). Hari 4: P10–P11 (1,4, dengan bantuan semua). Hari 5: P12 (3 koordinasi), review dan submit. Bila hanya 2–3 hari, prioritaskan makalah, diagram dan unit/integration test kuota; kurangi load stress, bukan integritas. Prototipe opsional. Jangan menunda makalah demi fitur tambahan.

## 12. Definition of done dan sumber
Setiap push: format `gofmt`, unit test relevan, go vet, bukti actual output, tidak ada secret, file docs/analysis diperbarui. Final: semua tugas D1–D7, hasil test apa adanya, 8–15 halaman, nama 4 anggota, referensi. `git tag -a v1.0-uas -m "UAS KRS prototype"; git push origin v1.0-uas` hanya setelah merge final. Tidak membuat klaim sistem resmi UNAIR.

Referensi teknis untuk makalah (cek versi dan tanggal akses saat final): instruksi UAS.docx; PostgreSQL 16 locking https://www.postgresql.org/docs/16/explicit-locking.html ; constraints https://www.postgresql.org/docs/16/ddl-constraints.html ; RabbitMQ reliability https://www.rabbitmq.com/docs/reliability ; confirms https://www.rabbitmq.com/docs/confirms ; k6 arrival-rate https://grafana.com/docs/k6/latest/using-k6/scenarios/executors/constant-arrival-rate/ ; Yii2 Active Record https://www.yiiframework.com/doc/guide/2.0/en/db-active-record ; Oracle documentation https://docs.oracle.com/en/database/ ; Go testing https://pkg.go.dev/testing .

## 13. Instruksi AI implementasi
Gunakan dokumen ini sebagai base prompt; jangan menyalin Mentora. Kerjakan hanya push yang diminta dan file yang dimiliki. Jangan mengubah kontrak publik atau asumsi bisnis tanpa kesepakatan tim. Jika ada inkonsistensi, jelaskan dan usulkan perubahan kecil melalui review kontrak tim sebelum implementasi. Berikan file lengkap, perintah PowerShell, migration, test, contoh output yang diharapkan (label expected), checklist; jangan mengaku menjalankan test jika tidak benar-benar dijalankan. Selalu batasi lab ke localhost. 

## 14. Master prompt ringkas untuk semua anggota

```text
TARGET_PUSH = 1
Gunakan MD ini sebagai kontrak tunggal dan ZIP unggahan sebagai satu-satunya kode awal. Kerjakan hanya TARGET_PUSH, pertahankan kode dan test push sebelumnya, jangan mengambil kode proyek dari GitHub. Audit file, daftar EDIT/BARU/HAPUS dan alasan MD, implementasi lengkap, jalankan tes bila memungkinkan, laporkan PASS/FAIL/NOT RUN. Berikan ZIP patch hanya file berubah dan daftar hapus terpisah. Sertakan perintah PowerShell dan Git untuk commit push-XX ke develop saja, serta handover. Jangan membuat feature branch atau melakukan push otomatis. Seluruh tes hanya localhost.
```
Ganti angka 1 sampai 12 sesuai PIC. Untuk Push 01 tanpa ZIP, buat hanya file awal yang diwajibkan. Untuk Push 02–12 gunakan ZIP kumulatif dari develop setelah milestone sebelumnya.
