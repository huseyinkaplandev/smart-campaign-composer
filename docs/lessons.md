# Dersler

Dilimlerde yaşanan hatalar. Her satır: ne oldu, neden oldu. Önlemler sonraki oturumda bağlanacak.

## D1

- `docker compose config` ve `docker compose exec` `.env`'deki API key'i gösterebiliyordu. Neden: izin listesi bu komutları daraltmıyordu (#36).
- Deny kalıpları `git -C . push`, `rm -fr` gibi yazımlarla atlatılabiliyordu. Neden: kalıplar yalnız tek yazımı kapsıyordu (#36).
- `ANTHROPIC_API_KEY` ihtiyacı olmayan container'lara da gidiyordu. Neden: compose'ta `env_file` servis ayrımı yapmadan verilmişti (reviewer).
- `/readyz` hata yanıtında DB detayı görünüyordu. Neden: hata metni yanıta olduğu gibi yazılıyordu (reviewer).
- Seed çıktısı testte sabitlenmemişti. Neden: golden fingerprint yoktu; seed değişse test fark etmezdi (reviewer).
- CI workflow izinleri daraltılmamıştı. Neden: `ci.yml`'de `permissions` tanımlı değildi (reviewer).
- Frontend dev bağımlılıkları kurulmadı. Neden: yerel shell'de `NODE_ENV=production`, `npm` `omit=dev` uyguluyor; `--include=dev` gerekti.

## D2

- Write aracı Go kaynağındaki `\u0074`, `\u200b` gibi escape'leri düz harfe ve ham görünmez karaktere çevirdi. Neden: araç içerikteki `\uXXXX`'i decode ediyor; escape testleri sessizce düz testlere dönüştü.
- "Derin dizi" testi 5 iç içe dizi kullanıyordu, JSON derinlik limitini (8) aşmıyordu. Neden: limit hesaplanmadan test verisi yazıldı; test hiçbir şey kanıtlamıyordu.
- Değer injection listesindeki `$1` SQL'deki gerçek placeholder ile eşleşip yanlış alarm verebilirdi. Neden: payload, SQL'de olmaması beklenen metinden bağımsız seçilmemişti.
- `main.go`'da `Pool` wiring eksikti, ama yapıldı sanıldı. Neden: özet kontrol edilmeden doğru kabul edildi; derleme hatası vermediği için yakalanmadı.
- Koşulda alan ya da operatör bilinmeyince anahtar ve değer kontrolleri atlanıyordu. Neden: parse ilk bilinmeyen adda erken dönüyordu (reviewer).
- İzin koşulu sabitleri export değildi; D5 kullanamazdı. Neden: tek paket düşünülerek yazıldı (reviewer).
- HTTP 200 testi yalnız sayıların tutarlı olduğuna bakıyordu. Neden: referans sorguyla birebir karşılaştırma yoktu (reviewer).
- İzin filtresinin kullanıcı elediği ve `Count`'un read-only tx kullandığı kanıtlanmıyordu. Neden: testler yalnız sonuca bakıyordu, yola bakmıyordu (reviewer).
- Timeout ve istek iptali 500 dönüyordu. Neden: DB hataları ayrıştırılmadan tek koda bağlanmıştı (reviewer).
- Test router'ları nil pool ile kuruluyordu. Neden: geçersiz kural testleri DB'ye ulaşmadığı için pool gereksiz sanıldı (reviewer).
- `docs/architecture.md`'de yeni endpoint yoktu. Neden: doküman güncellemesi dilim listesinde değildi (reviewer).
- `make verify` frontend adımında kırmızı oldu: `npm ci` `ENOTEMPTY`, ardından `vue-tsc: command not found`. Neden: Stop hook ve verifier aynı anda `make verify` çalıştırdı, iki `npm ci` aynı `node_modules`'u sildi (#47).
