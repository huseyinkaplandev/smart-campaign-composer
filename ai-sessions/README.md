# ai-sessions

Bu klasördeki oturum dosyaları ve [INDEX.md](INDEX.md), `scripts/ai-sessions.ts` ile üretildi (`make ai-sessions`). Elle düzenlenmez; script her çalıştığında yeniden yazılır. Tek istisna elle eklenen [codex-review.md](codex-review.md) dosyasıdır: aynı kurallarla maskelendi, script yalnız index'e bağlar, sızıntı taraması okur. Kaynak, bu repoya ait iki Claude Code proje klasöründeki ana oturum `.jsonl` dosyalarıdır. Teslim oturumu, script çalıştığı ana kadarki haliyle yer alır.

Her dosyada benim mesajlarım, asistanın metni ve araç çağrıları (tek satır, en fazla 150 karakter) vardır.

**Çıkarılanlar:** alt ajan oturumları, araç çıktıları (seçmeli sorulara verdiğim cevaplar da araç çıktısıdır), görseller, düşünme blokları, sistemin ve hook'ların eklediği mesajlar, context özetleri.

**Maskelenenler:** API anahtarları, token'lar, private key'ler, `..._KEY=` / `..._TOKEN=` / `..._SECRET=` / `..._PASSWORD=` değerleri, bağlantı adreslerindeki parolalar, e-posta adresleri, ev dizinindeki kullanıcı adı ve repoda olmayan `~/scc-mask.txt` dosyasındaki kelimeler (büyük/küçük harf ayırmadan). Yerlerinde `[MASKED_...]` etiketi durur. Commit hash'lerine dokunulmaz. `node scripts/ai-sessions.ts scan` ayrı kurallarla sızıntı arar, yalnız dosya ve satır numarası yazar.

Planlama ve prompt taslakları için ayrı bir kişisel Claude oturumu kullandım; kişisel veri içerdiği için export'a dahil değil. Ayrıca ikinci gözden geçirme için Codex'i ([prompt ve cevap](codex-review.md)) ve tasarım denemesi için Antigravity'yi kullandım.
