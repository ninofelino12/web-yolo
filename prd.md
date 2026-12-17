Product Requirements Document (PRD)
Aplikasi Web Golang Deteksi Orang & Binatang (Kamera HP)
Atribut
	Detail
	Nama Proyek
	cam-detector
	Versi Dokumen
	1.0
	Platform
	Web Mobile (Browser HP) + Backend Golang
	Modul Integrasi
	github.com/felinonino500-maker/felino-mod
	Status
	Draft Awal
	1. Ringkasan Produk
Aplikasi web berbasis Golang yang memanfaatkan kamera ponsel (HP) untuk mendeteksi objek secara berkala melalui browser. Aplikasi ini dirancang untuk memberikan peringatan visual langsung di layar kamera:
* Jika objek yang terdeteksi adalah orang, aplikasi menampilkan tulisan maling.
* Jika objek yang terdeteksi adalah binatang, aplikasi menampilkan nama binatang tersebut.
2. Tujuan & Sasaran
* Menyediakan antarmuka web ringan yang dapat langsung dibuka dari browser HP tanpa instalasi aplikasi native.
* Mengintegrasikan logika deteksi backend dengan modul github.com/felinonino500-maker/felino-mod melalui pola adapter agar mudah disesuaikan dengan API asli modul.
* Memberikan respons visual yang jelas, cepat, dan mudah dibedakan antara peringatan orang (maling) dan identifikasi binatang.
3. Ruang Lingkup (Scope)
Termasuk dalam Ruang Lingkup (In-Scope)
* Akses kamera HP (belakang environment maupun depan user) melalui getUserMedia.
* Pengiriman frame gambar periodik (JPEG) dari browser ke server Golang via endpoint POST /api/detect.
* Pemrosesan dan dekode gambar di backend Golang (image/jpeg, image/png).
* Pemetaan hasil deteksi:
   * Kategori person (person, human, man, woman, child, orang, people) \rightarrow label "maling".
   * Kategori animal \rightarrow nama binatang sesuai hasil deteksi mentah.
   * Kategori none \rightarrow tidak ada objek.
* Kontrol pengguna sederhana: tombol Mulai/Stop Deteksi dan Ganti Kamera.
Di Luar Ruang Lingkup (Out-of-Scope)
* Perekaman video atau penyimpanan riwayat gambar ke database.
* Notifikasi eksternal (WhatsApp, Telegram, email, atau sirene fisik).
* Autentikasi pengguna / multi-tenant.
4. Kebutuhan Fungsional
ID
	Fitur
	Deskripsi
	FR-01
	Akses Kamera Mobile
	Browser HP meminta izin kamera dan menampilkan live preview dengan dukungan ganti kamera depan/belakang.
	FR-02
	Pengambilan Frame
	Saat mode deteksi aktif, frontend mengambil frame dari elemen <video> ke <canvas> setiap 700 ms dalam format JPEG (kualitas 0.75).
	FR-03
	Endpoint Deteksi
	Backend menyediakan POST /api/detect dengan batas ukuran payload maksimal 5 MB dan mengembalikan JSON (category, label, raw_label, score).
	FR-04
	Integrasi felino-mod
	Fungsi DetectFrame bertindak sebagai adapter yang memanggil modul github.com/felinonino500-maker/felino-mod.
	FR-05
	Pemetaan Label
	Fungsi MapLabelToAlert mengubah label orang menjadi "maling" (badge merah) dan mempertahankan nama binatang untuk hewan (badge hijau).
	FR-06
	Penyajian Frontend
	Server Golang menyajikan web/index.html secara langsung menggunakan embed.FS dari satu biner aplikasi.
	5. Arsitektur & Struktur Proyek
cam-detector/
├── go.mod
├── main.go         # HTTP server, embed frontend, endpoint /api/detect
├── detector.go     # Adapter felino-mod & fungsi MapLabelToAlert
└── web/
   └── index.html  # UI kamera HP & pengiriman frame berkala

Kontrak Respons API (POST /api/detect)
{
 "category": "person | animal | none",
 "label": "maling | <nama_binatang> | \"\"",
 "raw_label": "<label_asli_dari_modul>",
 "score": 0.92
}

6. Kebutuhan Non-Fungsional & Kendala Teknis
* Keamanan Browser (HTTPS): Browser HP umumnya memblokir navigator.mediaDevices.getUserMedia pada koneksi HTTP non-lokal. Pengujian di HP wajib menggunakan HTTPS (mis. reverse proxy, Cloudflare Tunnel, atau sertifikat lokal mkcert).
* Kompatibilitas Format: Backend mendukung input gambar JPEG dan PNG dengan validasi ukuran maksimal 5 MB per permintaan.
* Performa: Interval pengiriman frame diatur pada 700 ms agar tetap responsif tanpa membebani jaringan seluler maupun CPU server.
7. Risiko & Dependensi
* Ketergantungan API felino-mod: Karena struktur fungsi/struct internal di dalam github.com/felinonino500-maker/felino-mod belum dipastikan, bagian pemanggilan di detector.go masih berupa placeholder adapter.
* Mitigasi: Isolasi seluruh pemanggilan felino-mod di dalam fungsi DetectFrame pada detector.go sehingga perubahan API tidak berdampak ke server HTTP maupun frontend.
8. Langkah Selanjutnya
1. Melengkapi pemanggilan fungsi/struct asli github.com/felinonino500-maker/felino-mod di dalam detector.go.
2. Menjalankan uji coba end-to-end melalui HP dengan koneksi HTTPS untuk memverifikasi akurasi deteksi label "maling" dan nama binatang.
3.