# Analisis Kondisi Saat Ini dan Akar Masalah (Tugas D1)

## 1. Alur Proses KRS Saat Ini
Alur eksekusi saat ini berjalan secara *synchronous* dari ujung ke ujung dengan satu titik penyimpanan bersama:

```mermaid
flowchart LR
    M[Mahasiswa 7.000 akun] --> L[8 Web Server PHP 7 / Smarty]
    L --> O[(Oracle Read/Write Tunggal)]
    I[Modul Magang Yii2] --> O
```

**Rangkaian Kejadian Penyebab Downtime:**
1. Sekitar 7.000 mahasiswa mengakses sistem bersamaan pada 15 menit pertama pembukaan KRS.
2. Mahasiswa melakukan *refresh* berulang untuk melihat sisa kuota dan sebagian login di banyak perangkat lalu menekan submit bersamaan.
3. Seluruh permintaan (baca katalog, validasi aturan fakultas, hingga penulisan KRS) masuk ke 8 web server PHP 7/Smarty dan diteruskan secara *synchronous* ke satu server database Oracle read/write.
4. Pada saat bersamaan, modul registrasi magang (Yii2) juga mengakses database Oracle yang sama.
5. Antrean koneksi, *lock wait*, dan transaksi yang memanjang menumpuk di database hingga menyebabkan *timeout* berantai dan sistem *down* (semester lalu selama 50 menit).

## 2. Pemisahan Fakta vs Dugaan

### Fakta (Dari Kasus UAS)
- Perkiraan beban puncak: ~7.000 mahasiswa pada 15 menit awal (Fakultas A & B seluruh angkatan; Fakultas C & D angkatan akhir).
- Sebagian mahasiswa melakukan *refresh* berulang dan submit bersamaan dari banyak perangkat menggunakan akun yang sama.
- Semester lalu sistem mengalami *downtime* selama 50 menit.
- Infrastruktur saat ini: 8 web server (PHP 7 + Smarty yang tidak dapat dinaikkan versinya) dan 1 server bare metal Oracle (read/write) tanpa dukungan resmi lagi.
- Aturan KRS berbeda di tiap fakultas; semester lalu terjadi error pada proses KRS salah satu fakultas.
- Modul registrasi magang (berbasis Yii2) berjalan bersamaan dengan periode KRS pada database yang sama.

### Dugaan (Belum Terverifikasi di Produksi)
1. *Refresh storm* dan submit ganda menghabiskan *connection pool* dan kapasitas baca/tulis.
2. ActiveRecord pada modul magang Yii2 memicu *locking* database yang lama.
3. Error aturan pada salah satu fakultas memperberat proses dan menjatuhkan fakultas lain.
4. Database Oracle tunggal merupakan *bottleneck* utama.

## 3. Rencana Pembuktian Dugaan (Oleh Admin/DBA Berwenang)
*Catatan: Mahasiswa tidak melakukan investigasi atau pengujian pada sistem produksi nyata.*

| Dugaan Penyebab | Data & Alat Investigasi | Kriteria Membenarkan | Kriteria Membantah |
|---|---|---|---|
| **Refresh storm & multi-device submit** | Access log web server; metrik request per akun, per endpoint, per detik. | Lonjakan `GET` katalog & `POST` submit duplikat berkorelasi langsung dengan *pool wait* dan lonjakan latency. | Rasio request per akun rendah atau tidak berkorelasi dengan waktu *timeout*. |
| **Locking modul magang (Yii2)** | `V$SESSION`, `V$SQL`, *blocking chain*, durasi transaksi, `DBMS_XPLAN`. | Terlihat rantai *blocking* dari query/transaksi modul magang yang menahan sesi KRS dalam durasi lama. | Tidak ditemukan rantai *blocking* antar sesi magang dan sesi KRS. |
| **Error aturan fakultas** | *Structured log*, *exception trace* per fakultas, durasi eksekusi validasi. | Error terkonsentrasi pada modul aturan fakultas tertentu dan menyebabkan transaksi terbuka lama (*long-running transaction*). | Error tersebar merata atau terjadi setelah database lebih dulu *timeout*. |
| **Oracle bottleneck** | Metrik CPU, Disk I/O, *lock wait*, jumlah koneksi aktif, *connection pool wait*, dan *throughput*. | *Throughput* database mendatar/menurun saat *concurrency* naik, disertai saturasi CPU/I/O atau *wait event* tinggi. | Resource database longgar sementara *bottleneck* terjadi di lapisan PHP/web server atau jaringan. |

## 4. Mengapa Menambah Web Server Tidak Menyelesaikan Masalah
Menambah jumlah web server (di luar 8 unit yang sudah ada) hanya memperbesar kapasitas penerimaan request di lapisan aplikasi, **bukan** kapasitas pemrosesan database Oracle tunggal. Justru sebaliknya, lebih banyak web server berarti lebih banyak koneksi paralel dan transaksi bersamaan yang menghantam database yang sama. Jika *bottleneck* berada pada *lock contention*, I/O, atau batas koneksi Oracle, penambahan web server akan memperparah antrean (*queueing*), meningkatkan *context switching*, dan mempercepat terjadinya *timeout*.