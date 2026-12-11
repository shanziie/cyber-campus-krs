# Kontrak Sistem Prototipe KRS (Frozen v2.0)

Dokumen ini menjadi acuan tunggal untuk implementasi Push 02–11. Perubahan kontrak hanya boleh dilakukan melalui kesepakatan seluruh anggota tim.

## 1. Batasan & Asumsi Sintetis
- **Fakultas:** A, B, C, D (masing-masing 1.750 akun sintetis, total 7.000 akun `demo0001` dst.).
- **Aturan SKS (Sintetis):** Fakultas A = 24 SKS, B = 21 SKS, C = 18 SKS, D = 24 SKS.
- **Kelas:** 30 kursi per kelas, 3 SKS per kelas, jadwal berupa slot integer, maksimal 8 kelas per submit.
- **Aturan Bisnis:** Semua kelas harus berasal dari fakultas mahasiswa sendiri, mata kuliah (`course_code`) unik, slot jadwal tidak bentrok. Satu pengajuan bersifat *all-or-nothing*.
- **Pengajuan:** Maksimal 1 pengajuan `QUEUED` aktif per mahasiswa per periode. Jika `REJECTED`/`FAILED`, boleh submit ulang. Jika `SUCCESS`, tidak bisa submit ulang pada periode prototipe.

## 2. Kontrak REST API
- **Base URL:** `http://127.0.0.1:8080/api/v1`
- **Format:** JSON, waktu ISO 8601 UTC, body maksimal 32 KiB.
- **Auth:** Bearer JWT HS256 (masa berlaku 15 menit, secret ≥ 32 karakter) untuk semua endpoint kecuali `/health/*` dan `/auth/login`.
- **Header Wajib Submit:** `Idempotency-Key: <UUID>`
- **Rate Limit (Redis Atomik):**
  - Login: 10 req/IP/menit
  - Katalog: 12 req/akun/menit (cache TTL 15 detik per fakultas)
  - Submit: 6 req/akun/menit
  - Polling status: 30 req/akun/menit
  - Jika melampaui batas: `429 Too Many Requests` dengan header `Retry-After`.
- **Fallback Redis Down:** Login & submit *fail-closed* (`503`); katalog fallback terbatas; status baca dibatasi lokal.

| Method | Path | Input | Sukses | Error |
|---|---|---|---|---|
| `GET` | `/health/live` | - | `200` | - |
| `GET` | `/health/ready` | - | `200` | `503` (DB/Redis gagal; broker degraded dilaporkan terpisah) |
| `POST` | `/auth/login` | `student_id`, `password` | `200` (`access_token`, `expires_in`) | `401`, `429`, `503` |
| `GET` | `/periods/current` | Bearer token | `200` (`id`, `opens_at`, `closes_at`) | `401`, `404` |
| `GET` | `/classes` | Query `period_id` | `200` (daftar kelas fakultas, `quota`, `remaining_estimate`, `as_of`) | `401`, `422`, `429`, `503` |
| `POST` | `/submissions` | `period_id`, `class_ids[]` + `Idempotency-Key` | `202` (baru/pending), `200` (replay terminal) | `400`, `401`, `409`, `422`, `429`, `503` |
| `GET` | `/submissions/{id}` | Bearer token (pemilik) | `200` (status pengajuan) | `401`, `404`, `429`, `503` |
| `GET` | `/krs/me` | Query `period_id` | `200` (daftar KRS *committed*) | `401`, `422`, `503` |

### Contoh Payload & Respons Submit
**Request:**
```json
{
  "period_id": "2026-ganjil-demo",
  "class_ids": ["A-001", "A-002"]
}