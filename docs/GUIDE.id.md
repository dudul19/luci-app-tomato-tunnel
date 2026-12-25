# Panduan Tomato Tunnel

[English](GUIDE.md) · **Bahasa Indonesia**

Panduan untuk versi terbaru; isi tiap versi ada di [Riwayat versi](#20-riwayat-versi). Nama menu ditulis dalam bahasa Inggris seperti di LuCI.

## Daftar isi

1. [Apa itu](#1-apa-itu)
2. [Kebutuhan](#2-kebutuhan)
3. [Instalasi](#3-instalasi)
4. [Mulai cepat](#4-mulai-cepat)
5. [Jenis akun](#5-jenis-akun)
6. [Tab Accounts](#6-tab-accounts)
7. [Tab Dashboard](#7-tab-dashboard)
8. [Mode: Manual, Fallback, Auto, Balance](#8-mode-manual-fallback-auto-balance)
9. [Balance](#9-balance)
10. [Change IP](#10-change-ip)
11. [Tab Usage](#11-tab-usage)
12. [Settings](#12-settings)
13. [Rules](#13-rules)
14. [Bot Telegram](#14-bot-telegram)
15. [Tab Log](#15-tab-log)
16. [Update](#16-update)
17. [Tag payload](#17-tag-payload)
18. [CPU dan RAM](#18-cpu-dan-ram)
19. [Masalah umum](#19-masalah-umum)
20. [Riwayat versi](#20-riwayat-versi)

---

## 1. Apa itu

Aplikasi tunnel untuk OpenWrt dan ImmortalWrt, diatur lewat LuCI (**Services › Tomato Tunnel**) atau bot Telegram. Semua perangkat di router ikut lewat tunnel tanpa aplikasi tambahan.

- **SSH**: Payload, TLS/SNI, WebSocket, Enhanced, dan SlowDNS.
- **ZiVPN**: host, port, dan password.
- **Xray**: VLESS, VMess, Trojan, sudah bawaan.
- **Zashboard**: traffic, koneksi, rule, dan log secara live, sudah bawaan.

## 2. Kebutuhan

- OpenWrt atau ImmortalWrt **23.05 atau lebih baru**.
- Arsitektur: `aarch64_generic`, `aarch64_cortex-a53`, `aarch64_cortex-a72`, `arm_cortex-a7`, `arm_cortex-a7_neon-vfpv4`, `arm_cortex-a9`, `arm_cortex-a9_vfpv3-d16`, `arm_cortex-a15_neon-vfpv4`, `mipsel_24kc`, `mips_24kc`, `x86_64`.
- Sekitar **16 MB** flash dan **64 MB** RAM kosong. Xray dan Zashboard sudah termasuk, tanpa add-on.

Cek arsitektur:

```sh
cat /etc/apk/arch        # OpenWrt 25.x dan lebih baru
opkg print-architecture  # OpenWrt 23.05 dan 24.10
```

## 3. Instalasi

1. Unduh file untuk router kamu dari **Releases**, salin ke `/tmp` di router.
2. Pasang:

   ```sh
   apk add --allow-untrusted /tmp/luci-app-tomato-tunnel_1.9.2_aarch64_generic.apk   # OpenWrt 25.x
   opkg install /tmp/luci-app-tomato-tunnel_1.9.2_aarch64_generic.ipk                # OpenWrt 23.05 / 24.10
   ```

3. Buka **Services › Tomato Tunnel**.

> Kalau memakai OpenClash atau PassWall, jangan sama-sama mode TUN. Set Tomato Tunnel ke **SOCKS5 only** dan pakai `127.0.0.1:1080` di sana.

### Uninstall

Tunnel, bot, routing, dan firewall dibersihkan otomatis. Tidak perlu reboot.

```sh
apk del luci-app-tomato-tunnel       # OpenWrt 25.x
opkg remove luci-app-tomato-tunnel   # OpenWrt 23.05 / 24.10
```

Akun dan pengaturan tetap disimpan. Untuk menghapusnya:

```sh
rm -f /etc/config/tomato-tunnel
rm -rf /etc/tomato-tunnel
```

Kalau OpenClash atau PassWall jadi aneh, restart sekali.

## 4. Mulai cepat

1. **Accounts › + Add account**, atau **Import** lalu tempel link atau pesan akun dari penjual.
2. **Test first**, lalu **Save & connect**.
3. **Dashboard** menampilkan **Connected** kalau LAN sudah lewat tunnel.

Supaya tersambung saat router menyala: **Settings › General › Start on boot**.

## 5. Jenis akun

### SSH

| Jenis | Fungsi |
|---|---|
| SSH Direct | SSH biasa |
| SSH + Payload | Kirim payload HTTP dulu |
| SSH + Payload + Enhanced | Payload dikirim per bagian di `[split]` |
| SSH + TLS | TLS dengan SNI, lalu SSH |
| SSH + Payload + TLS (+ Enhanced) | TLS, payload, lalu SSH |
| SSH + SlowDNS | SSH lewat DNS (dnstt) |
| SSH + Payload + SlowDNS | Payload lewat SlowDNS |

Kolom:

- **Bug host**: SNI TLS dan `[bug]` di payload.
- **Payload text**: lihat [bagian 17](#17-tag-payload).
- **Server host**, **Bug host**, **Remote proxy** bisa diisi `[rotate=a;b;c]` atau `[random=a;b;c]`.
- **[split] delay**: jeda antar bagian payload (default 1000 ms).
- **Remote proxy**: sambung lewat `ip:port`.
- **UDPGW port**: UDP untuk game dan telepon (default `7300`, `0` = mati).
- **Allow insecure**: lewati cek sertifikat (default nyala, biasa untuk bug host).
- **SlowDNS**: NS, public key, jenis record, resolver, ukuran EDNS0, dan KCP window.
  - **Record type**: Automatic mencoba tiap jenis. TXT, NULL, CNAME, HTTPS, SVCB, DNSKEY, A, AAAA, NS, MX, SRV.
  - **Resolver**: **Auto** (DNS operator dari modem), Cloudflare DoH, atau isi sendiri (`1.2.3.4`, `1.2.3.4:53`, `https://…`, `dot:host:853`).
  - **EDNS0 size** (512–4096, bawaan 1400) dan **KCP window** (bawaan 512): biarkan bawaan.
  - **UDP sockets** (1, 2, atau 4, bawaan 1): jumlah port UDP untuk query. Bisa lebih cepat di sebagian jaringan, tersendat di jaringan lain.
  - **Extra polls** (0–4, bawaan 1): query tambahan per jawaban. Lebih banyak = download lebih cepat, tapi resolver sibuk bisa membuangnya.

Server Dropbear lama: **Settings › Network › SSH compatibility** (Auto sudah menanganinya).

### ZiVPN

Host, port UDP, password. TCP dan UDP.

### Xray

VLESS, VMess, atau Trojan lewat TCP, WebSocket, HTTPUpgrade, gRPC, atau XHTTP, dengan TLS atau tanpa TLS. TCP dan UDP. Tempel link di **Import from link**.

- **Over SlowDNS**: Xray lewat DNS (server Tomato 3.8+), dengan WebSocket, HTTPUpgrade, atau XHTTP. Kolom sama seperti SSH SlowDNS.
- **Payload**: payload dikirim dulu, lalu request milik Xray. Untuk TCP, WebSocket, atau HTTPUpgrade dengan Security None atau TLS (bukan gRPC, XHTTP, atau SlowDNS).
  - **Enhanced**: kirim per bagian di `[split]`, balasan dibuang sampai `101`.
  - **Send payload** (khusus TLS): **Inside TLS** (biasanya) atau **Before TLS**.
  - **Bug host**, **Payload text** (tag sama seperti SSH, kosong = GET sederhana), **[split] delay**, **Remote proxy**, **User-Agent**.
  - Server asli di **Address**, bug host di **Bug host** / **SNI**.

### Kolom di semua akun

- **Go out through**: modem yang dipakai akun ini. **Auto** kalau satu modem, atau pilih interface-nya (mis. `wan (wwan0)`, `hp (usb0)`).
- **Balance weight**: porsi di Balance, 1–5.
- **Expires on**: pengingat sebelum habis; akun kedaluwarsa dilewati.
- **Show on Dashboard**: mati = akun cadangan, tidak dipakai Fallback, Auto, atau Balance.

## 6. Tab Accounts

- **Mode**: Manual, Fallback, Auto, Balance. Ikon petir = tes semua akun dengan login sungguhan.
- **+ Add account**, **Import**, **Share link**, **Backup / restore** (.json), dan per akun **Edit**, **Delete**, **Test**.
- Klik kartu untuk pindah tanpa putus. Geser untuk mengurutkan; Fallback mengikuti urutan ini.
- Warna kartu: SSH hijau toska, SlowDNS ungu, ZiVPN oranye, VLESS biru, VMess nila, Trojan merah muda.

## 7. Tab Dashboard

- **Status**: kondisi, akun, lama tersambung, **Start / Restart / Stop / Change IP / Zashboard**.
- **Angka**: speed live, download, upload, ping, hari ini. IP publik sebagian disamarkan.
- **Site check**: Google, YouTube, WhatsApp, Instagram, TikTok, dan Netflix lewat tunnel, tiap 5 menit selama halaman terbuka.
- **Modems**: IP dan Change IP per modem (kalau lebih dari satu).
- **Balance**: speed, porsi, ping, dan koneksi per akun (mode Balance).

Pindah akun dan mode ada di [tab Accounts](#6-tab-accounts) atau di Zashboard.

### Zashboard

Traffic, koneksi, rule, dan log secara live, sudah bawaan. Menggantikan tab Connections di 1.8.x.

- Buka lewat tombol **Zashboard** di Dashboard. Langsung tersambung, tanpa layar setup.
- **Proxies**: pindah akun, mode, dan pilihan grup. **Connections**: perangkat, situs, akun, rule, speed; tutup satu atau semua. **Rules**: rule yang dipakai. **Logs**: log tunnel.
- **Settings › Zashboard**: **Clash API** nyala/mati (mati = tanpa RAM tambahan), **Listen on** LAN atau router saja, **Port** (bawaan `9696`), **Secret** (dibuat saat start pertama).
- WAN tetap ditutup firewall. Tombol yang tidak berlaku untuk Tomato Tunnel (upgrade core, TUN, port, update GEO…) disembunyikan.

## 8. Mode: Manual, Fallback, Auto, Balance

| Mode | Fungsi |
|---|---|
| **Manual** | Tetap di satu akun. |
| **Fallback** | Pindah ke akun berikutnya setelah 3 kali gagal. Kembali ke akun pilihan kalau sudah jalan lagi (dicek tiap 5 menit). |
| **Auto** | Pindah ke akun yang minimal 20 ms lebih cepat (tiap 5 menit). |
| **Balance** | Beberapa akun sekaligus berbagi traffic. |

## 9. Balance

Beberapa akun jalan bersamaan (bisa beda modem), koneksi LAN dibagi ke semuanya.

### Beberapa modem

Setiap modem butuh interface sendiri (**Network › Interfaces**) dengan **Use default gateway** nyala dan **gateway metric berbeda** (mis. `wan` 10, `hp` 20). **Status › Routes** harus menampilkan satu `default` per modem.

### Langkah

1. Atur **Go out through** per akun (A → `wan`, B → `hp`).
2. Opsional: **Balance weight**, lebih tinggi untuk modem yang lebih cepat.
3. **Dashboard**: pilih **Balance**, klik kartu untuk menambah atau mengeluarkan akun (garis putus-putus = ikut Balance).
4. **Start**.

### Cara kerja

- Koneksi baru bergantian sesuai weight (weight 3 dan 1: A, A, B, A…).
- UDP dibagi per aliran. Akun yang membawa UDP: Xray, ZiVPN, SSH dengan UDPGW.
- YouTube tetap di satu akun, jadi video tidak error.
- Akun dengan ping terbaik jadi akun utama (paling cepat ganti tiap 10 menit).
- Akun yang gagal 2 kali cek dilewati sampai jalan lagi.
- Semua akun Xray memakai **satu proses Xray** (hemat ~40 MB RAM per akun tambahan).

**Balance: same account per site** (Settings › General): satu situs tetap di satu akun 10 menit, untuk bank dan game. Default mati.

### Perlu diketahui

- Satu koneksi hanya dapat speed satu akun; speed bertambah kalau koneksinya banyak.
- Satu akun di dua modem = dua IP; akun limit 1 IP bisa terkunci.
- SlowDNS dapat porsi kecil; lebih cocok jadi cadangan.

## 10. Change IP

**Settings › Change IP** meminta IP baru ke operator, lalu tunnel tersambung ulang.

| Metode | Cara |
|---|---|
| Restart interface | `ifdown` / `ifup` (kebanyakan modem RNDIS/QMI) |
| Airplane mode (AT) | Perintah AT ke port modem (**Detect** mencarinya) |
| ModemManager | `mmcli` mati / nyala |
| HiLink / Orbit | Pindai jaringan lewat web API modem: modem lepas dari jaringan lalu tersambung lagi |
| HP Android (ADB) | Mode pesawat di HP yang di-tethering |

- **+ Add modem**: tiap modem punya metode, interface, jadwal, dan rentang IP sendiri.
- **Interface**: interface modem ini (**Network › Interfaces**). Wajib benar.
- **Wait in between**: lama modem dimatikan, minimal 1 detik. Tidak dipakai untuk HiLink.
- **Max tries**: batas percobaan (1–20).
- **After failed connects**: ganti IP otomatis setelah beberapa kali gagal tersambung.
- **Every (minutes)**: ganti terjadwal tiap sekian menit (maks 10080 = 7 hari), `0` = mati. Jalan selama tunnel nyala; waktu berikutnya tampil di daftar modem. Setelan jam lama otomatis dihitung ke menit.
- **Keep trying until the IP is in**: rentang IP yang dicari. Kosong = IP apa saja.

Contoh di tab **Log**:

```
New IP 10.13.200.65 OK (was 10.21.4.7)
New IP 10.88.1.2 (was 10.13.200.65), not in 10.1-10.19 · try 2/10
```

### Contoh 1: hanya ganti IP

- **Keep trying until the IP is in**: kosong.
- **Max tries**: `1`.
- **Wait in between**: `5`.

### Contoh 2: bug hanya konek di IP tertentu

Bug jalan di IP **10.1–10.19** atau **10.130–10.159**. **+ Add range** dua kali:

| From | To | Kolom Means |
|---|---|---|
| `10.1` | `10.19` | 10.1.0.0 – 10.19.255.255 |
| `10.130` | `10.159` | 10.130.0.0 – 10.159.255.255 |

- Tulis dua angka depan; sisanya diisi otomatis.
- IP cocok kalau masuk **salah satu** baris.
- **Max tries**: `10` atau lebih.
- Kolom **Means** merah = isian salah.

### Salah setting yang sering terjadi

| Salah | Akibat | Benar |
|---|---|---|
| Rentang diisi padahal hanya mau ganti IP | Ganti IP terus sampai Max tries habis, lalu dianggap gagal | Kosongkan rentang |
| `From` lebih besar dari `To`, misal `10.130` – `10.59` | Tidak pernah cocok (Means: *"To" is lower than "From"*) | `From` selalu angka kecil, `To` angka besar |
| Hanya isi `From` = `10.1`, `To` kosong | Dibaca sebagai awalan teks: cocok juga dengan 10.10–10.19 dan 10.100–10.199 | Isi `To` juga, atau akhiri dengan titik: `10.1.` |
| Rentang terlalu lebar, misal `10.0` – `100.255` | Hampir semua IP cocok, jadi sama saja seperti tanpa rentang | Persempit sesuai IP yang memang jalan |
| **Max tries** `1` padahal rentang diisi | Hanya satu kali coba, hampir selalu gagal | `5`–`20` |
| **Interface** salah atau masih bawaan (`wwan`) padahal modem di `wan`/`eth1`/`usb0` | IP modem tidak terbaca, rentang 10.x tidak pernah cocok | Pilih interface modem yang benar |

### IP mana yang dicek

Cocok salah satu sudah cukup.

| IP | Contoh | Dari mana |
|---|---|---|
| IP modem (lokal / CGNAT) | `10.13.200.65` | Interface modem di router, atau web API untuk HiLink |
| IP publik | `182.6.40.90` | Situs cek IP (ip-api.com dan lain-lain) lewat modem |

Bug biasanya bergantung pada **IP modem 10.x**, jadi pakai rentang 10.x. IP modem ada di log dalam kurung: `182.6.40.90 (10.13.200.65)`.

- **HiLink / Orbit** (misalnya E3372 versi HiLink): IP dibaca dari web API modem, jadi isi **Modem address**, username, dan password.
- Tanpa kuota reguler IP publik bisa kosong; rentang tetap jalan pakai IP modem.

CIDR atau awalan di **From** saja:

| Isi From | Artinya |
|---|---|
| `114.12.0.0/14` | 114.12.0.0 sampai 114.15.255.255 |
| `114.12.` | Semua IP berawalan 114.12. (akhiri dengan titik) |

## 11. Tab Usage

Traffic per hari, bulan, akun, dan perangkat (perangkat butuh TUN). **Period starts on day** = tanggal paket diperpanjang. **Warn at (GB)** memberi peringatan kuota. **Show all** menampilkan semua perangkat.

## 12. Settings

### General

| Pengaturan | Fungsi |
|---|---|
| Start on boot | Tersambung saat router menyala |
| Profile selection | Manual / Fallback / Auto / Balance |
| Fallback: go back | Kembali ke akun pilihan kalau sudah jalan lagi |
| Block QUIC (UDP 443) | **Auto** (default): nyala, kecuali ZiVPN. YouTube lebih stabil; game dan telepon tidak terpengaruh |
| Balance: same account per site | Lihat [bagian 9](#9-balance) |
| Warn before expiry | 1, 3, atau 7 hari |
| Connection check URL | Default `http://cp.cloudflare.com/generate_204` |
| Unified delay | Ping tanpa handshake |
| Check every / Failures before reconnect | Default 5 detik / 3 |
| Parallel SSH sessions | 1–4 |

### Schedule

Setiap baris: **jam**, **hari**, **aksi**, nilai, **until**.

- **Use account** / **Set mode** / **Set routing**: pindah di jam itu, kembali saat **until** (kosong = tetap).
- **Tunnel on/off**: **Off** = mati di rentang itu, **On only** = nyala hanya di rentang itu.
- Boleh lewat tengah malam. Pakai jam router.

| Contoh | Time | Days | Action | Nilai |
|---|---|---|---|---|
| Akun malam | 00:00 | Every day | Use account | Akun malam until 06:00 |
| Mati saat tidur | 01:00 | Every day | Tunnel on/off | Off until 06:00 |
| Hanya jam kantor | 08:00 | Mon–Fri | Tunnel on/off | On only until 17:00 |
| Balance di malam hari | 19:00 | Every day | Set mode | Balance until 23:00 |

### Network

| Pengaturan | Fungsi |
|---|---|
| Traffic mode | **TUN** (disarankan), TCP redirect, atau SOCKS5 only |
| SOCKS5 port / listen | Default `127.0.0.1:1080` |
| Outgoing interface | Jalan keluar untuk akun yang Auto |
| DNS through the tunnel / DNS server | DNS lewat tunnel, default `1.1.1.1` |
| Manage dnsmasq | Arahkan dnsmasq ke DNS tunnel, dikembalikan saat Stop. Juga menampilkan perangkat di baris Blocked |
| Router traffic through the tunnel | Speedtest, opkg, curl di router ikut lewat tunnel (default nyala) |
| Direct IPs / devices | Tidak lewat tunnel, satu per baris |
| Direct sites, Indonesian IPs, ad blocking | Pindah ke [Rules](#13-rules); pengaturan lama dipindahkan otomatis |
| Tailscale | Lihat di bawah |
| SSH compatibility | Auto / Legacy / Modern |

**Tailscale** (kalau terpasang di router, mode TUN):

- Lewat tunnel, tidak perlu kuota reguler.
- LAN bisa membuka alamat 100.x, LuCI bisa dibuka lewat Tailscale.
- Router bisa jadi exit node.
- Jalankan `tailscale up --accept-dns=false`.

### Telegram, Appearance, About & update

- **Telegram**: [bagian 14](#14-bot-telegram).
- **Appearance**: enam banner (Happy New Year baru), gambar sendiri (JPG/PNG/WebP, ~1200×200, maks 500 KB), atau tanpa banner.
- **Zashboard**: [bagian 7](#zashboard).
- **About & update**: [bagian 16](#16-update).

## 13. Rules

**Settings › Rules** menentukan situs mana yang lewat tunnel, keluar langsung lewat modem, atau diblokir. Berlaku di semua mode dan semua protokol.

| Pengaturan | Fungsi |
|---|---|
| Routing | **Rule**: pakai rule list dan grup. **Global**: semua ke satu tujuan (Global uses: Tunnel, grup, satu akun, atau Direct); rule dengan aksi **Block** (dari daftar mana pun, termasuk buatan sendiri) tetap memblokir, rule lain diabaikan. Tanpa rule Block, semua lewat Global uses. **Direct**: semua lewat modem tanpa tunnel, tidak ada yang diblokir, tunnel tetap tersambung. Bisa juga diganti di Zashboard (Rule / Global / Direct) dan lewat Schedule |
| When nothing matches | Hanya untuk Rule. Tujuan kalau tidak ada rule yang cocok: **Tunnel** (default), Direct, Block, atau salah satu grup |
| Blocked sites | **Answer DNS with 0.0.0.0** (disarankan): diblokir sejak DNS, tidak memakai tunnel. Butuh DNS through the tunnel dan Manage dnsmasq. **Drop the connection only**: hanya koneksinya yang diputus |

### Groups

Grup membuat sebagian situs memakai akun lain, misalnya bank lewat akun A dan streaming lewat akun B, bersamaan, tanpa mode Balance. Rule diarahkan ke nama grup.

| Type | Akun yang dipakai |
|---|---|
| Select | Dipilih sendiri di tabel Groups atau di Zashboard › Proxies |
| Fastest | Ping terendah, dicek tiap 5 menit selama grup dipakai |
| Fallback | Yang pertama tersambung, dari atas ke bawah |

- Isi grup: akun, **Tunnel** (akun di Dashboard, atau Balance), **Direct**, atau grup lain.
- Akun baru disambungkan saat ada situs yang memakainya, dan diputus setelah 5 menit tidak dipakai. Akun yang sudah tersambung sebagai akun Dashboard atau Balance dipakai bersama.
- Paling banyak 3 akun SSH / ZiVPN tersambung sekaligus untuk grup. Akun Xray tidak dihitung.
- **When none works**: kalau semua isi grup gagal, pakai Tunnel atau Block.
- Maksimal 8 grup. Mengganti nama grup ikut mengganti rule yang memakainya; menghapus grup memindahkan rule-nya ke Tunnel.

### Rule list

Dicek dari atas; rule pertama yang cocok yang dipakai. Urutan diubah dengan tombol panah.

| Type | Cocok dengan | Contoh |
|---|---|---|
| DOMAIN-SUFFIX | Domain dan semua subdomainnya | `klikbca.com` |
| DOMAIN | Hanya nama itu | `api.contoh.com` |
| DOMAIN-KEYWORD | Nama situs yang mengandung kata itu | `ads` |
| IP-CIDR | Satu IP atau rentang | `10.0.0.0/8` |
| GEOIP | Semua IP Indonesia | `ID` |
| DST-PORT | Satu port atau rentang | `5000-5100` |
| RULE-SET | Daftar dari Rule-sets | `Ads` |

- **Action**: Tunnel, Direct, Block, atau nama grup.
- **Add rule** menerima beberapa nilai sekaligus, satu per baris.
- **Import Clash rules…**: tempel bagian `rules:` dari config Clash, atau tekan **Choose file…** untuk membacanya dari file config (hanya `rules:` yang diambil, password akun tidak ikut). Tiap grup bisa tetap jadi grup (**Keep as group**, isinya Tunnel dulu, akun dicentang sendiri di Groups) atau dipetakan ke Tunnel, Direct, atau Block; `MATCH` menjadi When nothing matches. Rule yang tidak didukung dilewati dan ditampilkan. RULE-SET harus ditambahkan dulu di Rule-sets.

### Rule-sets

Daftar domain atau IP dari link (`https://…`) atau file di router.

- Format: daftar domain, hosts, adblock (`||situs^`), Clash list, atau Clash YAML (`payload:`).
- **Upload file…** menyalin daftar dari HP atau komputer ke `/etc/tomato-tunnel/lists/` dan mengisi path-nya. File teks maksimal 32 MB.
- **Check file** / **Test link** menampilkan format dan jumlah entri sebelum disimpan.
- Disimpan di router, jadi rule tetap jalan saat link mati.
- Link diunduh lewat tunnel selama tunnel tersambung, kalau belum tersambung lewat direct.
- **Update every**: 12 jam sampai 7 hari, atau hanya saat **Update all**. File di router dibaca ulang kalau isinya berubah.
- Mengubah isi: edit daftar di link atau file sumbernya, lalu **Update all**. Salinan di `/etc/tomato-tunnel/rulesets/` diganti setiap update, jangan diedit.
- File sendiri taruh di `/etc/tomato-tunnel/lists/`, ikut tersimpan saat sysupgrade.

### Contoh: blokir iklan

1. **Add rule-set**: Name `Block`, Link `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/block.yaml`.
2. **Add rule**: Type RULE-SET, `Block`, Action **Block**.
3. **Routing** = Rule, **Blocked sites** = Answer DNS with 0.0.0.0, lalu **Save & Apply**.

Pilihan daftar:

| Daftar | Link | Entri | RAM |
|---|---|---|---|
| rules-tomato-tunnel Block: oisd big + iklan dan tracker tambahan (disarankan) | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/block.yaml` | ~225 ribu | ~5 MB |
| oisd big | `https://big.oisd.nl/domainswild2` | ~214 ribu | ~18 MB |
| oisd small (router RAM kecil) | `https://small.oisd.nl/domainswild2` | ~64 ribu | ~6 MB |
| oisd nsfw (situs dewasa) | `https://nsfw.oisd.nl/domainswild2` | ~445 ribu | ~38 MB |
| oisd nsfw small | `https://nsfw-small.oisd.nl/domainswild2` | ~16 ribu | ~2 MB |

Daftar oisd dari [oisd.nl](https://oisd.nl) (GPL-3.0), diperbarui setiap hari.

Iklan dari domain yang sama dengan kontennya (misalnya iklan YouTube) tidak bisa diblokir lewat DNS.

### Contoh: daftar siap pakai (rules-tomato-tunnel)

[rules-tomato-tunnel](https://github.com/dudul19/rules-tomato-tunnel) berisi daftar yang siap dipakai di Tomato Tunnel (format Clash YAML).

| Name | Isi | Entri | Link |
|---|---|---|---|
| Direct | Alamat LAN dan lokal | 14 | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/direct.yaml` |
| Bank | Bank, e-wallet, paylater, investasi, layanan lokal | ~230 | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/bank.yaml` |
| Block | Iklan dan tracker (oisd big + tambahan) | ~225 ribu | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/block.yaml` |
| Streaming | YouTube, Netflix, TikTok, Spotify, live dan video | ~400 | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/streaming.yaml` |
| Games | Game online | ~1.600 | `https://raw.githubusercontent.com/dudul19/rules-tomato-tunnel/main/rules/games.yaml` |

Situs lain lewat tunnel, jadi tidak perlu daftar.

1. **Rule-sets › Add rule-set**: tambahkan kelima daftar di atas, Name harus sama persis dengan tabel.
2. **Import Clash rules…**: tempel rule ini, lalu pilih **Keep as group** untuk Bank, Streaming, dan Games:

   ```
   rules:
     - RULE-SET,Direct,DIRECT
     - RULE-SET,Bank,Bank
     - RULE-SET,Block,REJECT
     - RULE-SET,Streaming,Streaming
     - RULE-SET,Games,Games
     - MATCH,Tunnel
   ```

   DIRECT menjadi Direct, REJECT menjadi Block, Tunnel tetap Tunnel.
3. **Groups**:
   - Tambah **Best Ping**: type Fastest, isi akun-akunmu. Selalu memakai akun dengan ping terendah.
   - Edit Bank, Streaming, Games: type Select, isi Tunnel, Best Ping, akun-akunmu, dan Direct, supaya bisa dipindah di Zashboard.
   - Saran pilihan: Bank = Tunnel (Direct kalau aplikasi bank menolak VPN), Streaming = akun untuk video, Games = Best Ping.
4. **Routing** = Rule, **Blocked sites** = Answer DNS with 0.0.0.0, lalu **Save & Apply**.

Urutan rule penting: Direct paling atas supaya router dan LAN tidak lewat tunnel, Bank sebelum Block supaya situs bank tidak ikut terblokir.

### Contoh: bank dan situs lokal langsung

| Type | Nilai | Action |
|---|---|---|
| DOMAIN-SUFFIX | `klikbca.com` | Direct |
| GEOIP | `ID` | Direct |

## 14. Bot Telegram

1. Buat bot di [@BotFather](https://t.me/BotFather), tempel token-nya.
2. **Enable bot**, simpan.
3. **Pair new admin**, kirim kodenya ke bot.

Fitur: status, pindah akun/mode, Change IP, start/stop, usage, kelola akun, update, backup, reboot. Notifikasi: putus/tersambung, pindah akun, login gagal, akun hampir habis, IP berubah, perangkat baru, update, laporan harian.

## 15. Tab Log

Level (Info, Debug, Errors), auto-scroll, unduh, hapus.

## 16. Update

**Settings › About & update** memasang rilis baru dari GitHub, pengaturan tetap. Channel Stable atau Beta.

- Dicek sekali sehari. Hanya pemberitahuan, tidak pernah memasang sendiri.
- Unduhan lewat tunnel kalau tunnel tersambung. Semua file diunduh dan dicek (SHA256) dulu, baru dipasang sekaligus.

## 17. Tag payload

Untuk payload SSH dan Xray. Huruf besar/kecil sama. Di Xray, jangan pakai header `Upgrade` kecuali server menjawabnya.

| Tag | Nilai |
|---|---|
| `[host]` `[port]` `[host_port]` | Host, port, `host:port` server |
| `[ip]` `[ip_port]` | IP server, `ip:port` |
| `[bug]` `[sni]` | Bug host (kosong: host server) |
| `[proxy]` `[proxy_host]` `[proxy_port]` | Remote proxy |
| `[method]` `[protocol]` `[ua]` | `CONNECT`, `HTTP/1.1`, User-Agent |
| `[raw]` | `CONNECT host:port HTTP/1.0` + baris kosong |
| `[netData]` | Sama, tanpa baris kosong |
| `[ws_key]` | `Sec-WebSocket-Key` acak |
| `[crlf]` `[lf]` `[cr]` `[lfcr]` | Ganti baris; ulangi dengan `[crlf*2]` |
| `[split]` | Kirim per bagian, jeda = **[split] delay** |
| `[delay]` / `[instant_split]` | Split dengan jeda 1,5 detik / tanpa jeda |
| `[rotate]` / `[random]` | Beberapa payload, bergiliran / acak |
| `[rotate=a;b;c]` / `[random=a;b;c]` | Satu nilai per sambungan (juga di host, bug host, proxy) |

Contoh:

```
GET / HTTP/1.1[crlf]Host: [bug][crlf]Upgrade: websocket[crlf]Connection: Upgrade[crlf]Sec-WebSocket-Key: [ws_key][crlf]Sec-WebSocket-Version: 13[crlf][crlf]
```

```
HEAD / HTTP/1.1[crlf]Host: [bug][crlf][crlf]PATCH / HTTP/1.1[crlf]Host: [host][crlf]Upgrade: websocket[crlf][crlf][split]HTTP/1.1[crlf][crlf]
```

## 18. CPU dan RAM

King3399 (RK3399, 2 GB), ImmortalWrt, mode TUN, rules mati, Speedtest by Ookla dari PC di LAN. 100 % = satu core.

| Kondisi | RAM diam | CPU speed penuh |
|---|---|---|
| Manual, SSH + TLS | ~31 MB | 124 % di 88 Mbps |
| Manual, Xray Trojan WS TLS | ~29 MB | 105 % di 93 Mbps |
| Balance, 2 akun Xray | ~31 MB (1.7.1: ~105 MB) | 116 % di 94 Mbps |

- Jalurnya mentok di sekitar 94 Mbps; core router masih tersisa.
- Akun SSH dan ZiVPN hanya menambah beberapa MB. Tailscale ~35–50 MB.
- Di S905X dan sejenisnya, Balance 80–100 Mbps bisa memakai 1,5–2 core.
- Rule-set: daftar iklan 224 ribu entri menambah sekitar 18 MB. Tidak dimuat saat Routing = Direct.

## 19. Masalah umum

**Modem kedua gagal "network unreachable"**: metric kedua interface sama, atau "Use default gateway" mati. Lihat [bagian 9](#9-balance).

**Speed test tidak bertambah**: pakai tes multi-koneksi, matikan "same account per site".

**"Login failed" di kartu**: akun terkunci, habis, atau password salah.

**Dropbear lama sering putus**: SSH compatibility ke Auto atau Legacy.

**"Another LuCI change is still waiting for Apply confirmation"**: konfirmasi atau batalkan perubahan di pojok kanan atas LuCI.

**YouTube "Terjadi masalah"**: biarkan Block QUIC di Auto.

**Bentrok dengan OpenClash atau PassWall**: jangan sama-sama mode TUN; set Tomato Tunnel ke SOCKS5 only.

**Tampilan masih lama setelah update**: refresh dengan Ctrl+Shift+R, atau hapus cache browser di HP.

**Iklan masih muncul**: DNS through the tunnel harus Yes dan Manage dnsmasq nyala. HP yang memakai Private DNS sendiri melewati blokir.

**Xray dengan payload: "server answered … not 101"**: nyalakan Enhanced, atau cek Bug host, Path, dan Host header.

## 20. Riwayat versi

| Versi | Isi utama |
|---|---|
| 1.0.0 | Klien SSH: Payload, TLS/SNI, WebSocket, Enhanced, SlowDNS |
| 1.1.0 | Dashboard, pindah akun langsung, Manual / Fallback / Auto, ZiVPN |
| 1.2.0 | Usage, Change IP, masa aktif akun, 11 arsitektur |
| 1.2.1 | Logo baru |
| 1.3.0 | Akun dan add-on Xray, Show on Dashboard, IP Indonesia langsung |
| 1.3.1 | Hanya Xray buatan Tomato Tunnel yang dipakai |
| 1.4.0 | Bot Telegram |
| 1.5.0 | Perbaikan Dropbear lama, Xray TUN lebih cepat |
| 1.6.0 | Multi modem, rentang IP, Go out through, Balance, tag payload baru, banner di semua tab |
| 1.7.0 | Tampilan baru, tab Connections, ping sungguhan, Fallback kembali, Block QUIC, Direct domains, Schedule |
| 1.7.1 | Jadwal tunnel on/off, DNS lebih cepat, notifikasi tidak telat lagi, Balance sesuai weight, perbaikan simpan di OpenWrt 24.10 |
| 1.7.2 | Satu proses Xray untuk Balance, perbaikan YouTube, Schedule "until", Tailscale lewat tunnel, Usage "Show all", perbaikan tampilan HP |
| 1.7.3 | Xray lewat SlowDNS, payload Xray, record SlowDNS HTTPS/SVCB/DNSKEY/A/AAAA, resolver Auto, EDNS0 dan KCP window, Stop tidak macet |
| 1.7.4 | Start dan Save tetap jalan saat ada Apply LuCI yang tertunda |
| 1.7.5 | Router traffic through the tunnel |
| 1.7.6 | Change IP untuk HiLink/Orbit |
| 1.7.7 | SlowDNS lebih cepat (UDP sockets, Extra polls) |
| 1.7.8 | Speed SlowDNS stabil, A/AAAA tidak macet |
| 1.7.9 | Start on boot menunggu WAN, SSH lebih jarang reconnect, Xray lebih lancar, Change IP ADB lebih akurat |
| 1.8.0 | Lebih ringan dan aman di router kecil, uninstall bersih, reconnect lebih cepat, banner Natal |
| 1.8.1 | Rules (Tunnel, Direct, Block per situs, rule-set dari link atau file, import Clash), kolom Rule di Connections, Change IP HiLink lewat pindai jaringan, SlowDNS UDP sockets bawaan 1 |
| 1.8.2 | Unduhan rule-set lewat tunnel, Upload file untuk rule-set, import Clash dari file |
| 1.9.0 | Xray bawaan (tanpa add-on, RAM sekitar 100 MB lebih hemat), Zashboard bawaan (menggantikan tab Connections), Site check di Dashboard, rule-set cuma butuh sepertiga RAM, update lebih aman, banner Happy New Year |
| 1.9.1 | Proxy group (Select, Fastest, Fallback, grup bertingkat), routing Rule / Global / Direct, kartu grup dan ping DIRECT di Zashboard, Change IP terjadwal per menit, akun grup lebih cepat tersambung lagi setelah Change IP, banner Happy New Year baru |
| 1.9.2 | Settings › Rules rapi di layar HP pada semua tema LuCI: pilihan Routing tidak menumpuk lagi, Groups, Rule list dan Rule-sets tampil sebagai kartu rapi dengan tombol satu baris |

---

Dibuat oleh [@dudulrealnofek](https://t.me/dudulrealnofek). Grup: [@tfnuklir](https://t.me/tfnuklir).
