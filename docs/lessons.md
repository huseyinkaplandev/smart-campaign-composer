# Dersler

Dilimlerde yaşanan hatalar. Her satır: ne oldu, neden oldu, şimdi ne yakalıyor (`Önlem:`). Önlem önceliği: test > `make verify` kontrolü > hook > CLAUDE.md kuralı. Dilim sonunda her yeni satırın önlemi yazılır.

## D1

- `docker compose config` ve `docker compose exec` `.env`'deki API key'i gösterebiliyordu. Neden: izin listesi bu komutları daraltmıyordu (#36). Önlem: settings allow'da yalnız `docker compose config -q`; `exec` ask'te (#36). Kural, test edilemez.
- Deny kalıpları `git -C . push`, `rm -fr` gibi yazımlarla atlatılabiliyordu. Neden: kalıplar yalnız tek yazımı kapsıyordu (#36). Önlem: deny her yazımı ayrı listeler; #36 bunun kaza önleyici olduğunu, sınır olmadığını yazar. Kural.
- `ANTHROPIC_API_KEY` ihtiyacı olmayan container'lara da gidiyordu. Neden: compose'ta `env_file` servis ayrımı yapmadan verilmişti (reviewer). Önlem: `make verify` → `scripts/check-guards.sh`; api dışında `ANTHROPIC_API_KEY` ya da `env_file` alan servis kırmızı.
- `/readyz` hata yanıtında DB detayı görünüyordu. Neden: hata metni yanıta olduğu gibi yazılıyordu (reviewer). Önlem: `TestReadiness` başarısız check'te gövdede yalnız `failed` bekler.
- Seed çıktısı testte sabitlenmemişti. Neden: golden fingerprint yoktu; seed değişse test fark etmezdi (reviewer). Önlem: `TestRunIsDeterministic` `goldenFingerprint` ile karşılaştırır.
- CI workflow izinleri daraltılmamıştı. Neden: `ci.yml`'de `permissions` tanımlı değildi (reviewer). Önlem: `make verify` → `scripts/check-guards.sh`; üst seviye `permissions:` olmayan workflow kırmızı.
- Frontend dev bağımlılıkları kurulmadı. Neden: yerel shell'de `NODE_ENV=production`, `npm` `omit=dev` uyguluyor; `--include=dev` gerekti. Önlem: Makefile `npm ci --include=dev`; eksikse `make verify` typecheck adımında kırmızı.

## D2

- Write aracı Go kaynağındaki `\u0074`, `\u200b` gibi escape'leri düz harfe ve ham görünmez karaktere çevirdi. Neden: araç içerikteki `\uXXXX`'i decode ediyor; escape testleri sessizce düz testlere dönüştü. Önlem: görünmez girdiler kod noktasından kurulur ve `TestSecurityGateInputsAreReal` kendini doğrular; ham görünmez karakter PostToolUse hook'ta ve `make verify`'da (`scripts/check-invisible.pl`) kırmızı (#48).
- "Derin dizi" testi 5 iç içe dizi kullanıyordu, JSON derinlik limitini (8) aşmıyordu. Neden: limit hesaplanmadan test verisi yazıldı; test hiçbir şey kanıtlamıyordu. Önlem: `TestSecurityGateLimitsAreEnforced` ve `TestSecurityGateLimitsAcceptTheirBounds` her limiti sınırın iki yanından dener.
- Değer injection listesindeki `$1` SQL'deki gerçek placeholder ile eşleşip yanlış alarm verebilirdi. Neden: payload, SQL'de olmaması beklenen metinden bağımsız seçilmemişti. Önlem: fuzz testi değerleri sentinel'le değiştirip SQL'i birebir karşılaştırır, substring aramaz (#51).
- `main.go`'da `Pool` wiring eksikti, ama yapıldı sanıldı. Neden: özet kontrol edilmeden doğru kabul edildi; derleme hatası vermediği için yakalanmadı. Önlem: `cmd/server` `TestAPIHandlerServesSegmentCountWithPool` gerçek handler'la count'a POST atar, 200 bekler.
- Koşulda alan ya da operatör bilinmeyince anahtar ve değer kontrolleri atlanıyordu. Neden: parse ilk bilinmeyen adda erken dönüyordu (reviewer). Önlem: `TestParseKeepsCheckingInsideCondition`.
- İzin koşulu sabitleri export değildi; D5 kullanamazdı. Neden: tek paket düşünülerek yazıldı (reviewer). Önlem: `segment_test` paketindeki `TestConsentPredicatesAreExported` dış paketten derlenir.
- HTTP 200 testi yalnız sayıların tutarlı olduğuna bakıyordu. Neden: referans sorguyla birebir karşılaştırma yoktu (reviewer). Önlem: `TestSegmentCountReturnsThreeNumbers` referans sorguyla birebir karşılaştırır.
- İzin filtresinin kullanıcı elediği ve `Count`'un read-only tx kullandığı kanıtlanmıyordu. Neden: testler yalnız sonuca bakıyordu, yola bakmıyordu (reviewer). Önlem: `TestCountRunsInReadOnlyTransactionWithTimeout` (tracer) ve `TestReadOnlyRejectsWrites`.
- Timeout ve istek iptali 500 dönüyordu. Neden: DB hataları ayrıştırılmadan tek koda bağlanmıştı (reviewer). Önlem: `TestSegmentCountTimeoutReturns504`.
- Test router'ları nil pool ile kuruluyordu. Neden: geçersiz kural testleri DB'ye ulaşmadığı için pool gereksiz sanıldı (reviewer). Önlem: `NewRouter` nil Pool'da panic; `TestNewRouterPanicsWithoutPool`.
- `docs/architecture.md`'de yeni endpoint yoktu. Neden: doküman güncellemesi dilim listesinde değildi (reviewer). Önlem: `make verify` → `scripts/check-guards.sh`; router.go'daki her route `docs/architecture.md`'de yoksa kırmızı.
- `make verify` frontend adımında kırmızı oldu: `npm ci` `ENOTEMPTY`, ardından `vue-tsc: command not found`. Neden: Stop hook ve verifier aynı anda `make verify` çalıştırdı, iki `npm ci` aynı `node_modules`'u sildi (#47). Önlem: verifier agent'ı kaldırıldı, tam doğrulama yalnız Stop hook'ta (#42); kilit PID'li, sahibi ölmüş kilit silinir (#47).

## Çalışma düzeni

- Edit aracı `old_string` içindeki escape metnini de decode etti; eşleşme bulunamadı. Neden: Write'taki decode Edit'in arama metninde de var. Önlem: kaynakta escape metni tutulmaz, girdiler kod noktasından ve `jsonEscape` ile kurulur; `TestSecurityGateInputsAreReal` ve `scripts/check-invisible.pl` bozulmayı yakalar (#48).
- Önceki oturumda `DECISIONS.md` Bash ile (heredoc/script) yazıldı; settings'teki `Edit(./DECISIONS.md)` `ask` kuralı hiç sormadı. Neden: `ask` yalnız Edit/Write aracını yakalar, Bash ile dosya yazmak onu atlar (#49 sınırı). Önlem: CLAUDE.md kuralı; `ask` altındaki dosyalar yalnız Edit/Write ile değişir. Kural, test edilemez; diff'i reviewer görür.
