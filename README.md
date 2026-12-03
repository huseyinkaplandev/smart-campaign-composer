# Smart Campaign Composer

Pazarlamacı bir kampanya brief'i yazar. Claude bir kitle kuralı ile SMS ve e-posta içeriği önerir, backend öneriyi doğrular, insan onaylar, worker sahte (mock) bir provider'a gönderir ve durum canlı izlenir.

**Ana fikir: LLM önerir, backend kuralları uygular, insan onaylar.** Claude'un ürettiği her şey bir öneridir. Backend onu şemaya, whitelist'lere ve kanal limitlerine göre doğrular; geçmeyen hiçbir şey ilerlemez. Gönderim yalnızca açık onaydan sonra başlar.

Kararlar ve gerekçeleri: [DECISIONS.md](DECISIONS.md). Ayrıntılı mimari: [docs/architecture.md](docs/architecture.md). API: [docs/api-contract.md](docs/api-contract.md).

## Kurulum

Yalnız Docker (Compose ile) gerekir. Repo kökünde:

```bash
docker compose up
```

İlk çalıştırma imajları derler, migration'ları uygular ve yaklaşık 5 bin kullanıcılık deterministik seed'i yükler. Sonra:

- Arayüz: http://localhost:8081
- API: http://localhost:8080 (`/healthz`, `/readyz`); `/readyz` `{"status":"ok",...}` dönünce kurulum hazırdır

`.env` gerekmez; dosya yoksa uygulama mock modda çalışır. Portlar doluysa `WEB_PORT` ve `API_PORT` verin: `WEB_PORT=9081 API_PORT=9080 docker compose up`. Testler test veritabanı için 5433 portunu kullanır; doluysa `TEST_DB_PORT` verin: `TEST_DB_PORT=15433 make test`. Bu değişkenler `make` hedeflerinde de geçerlidir. Arka planda çalıştırmak için `docker compose up -d`. Kod değiştiyse `make up` imajları yeniden derler. Kapatmak için `Ctrl+C` (arka plandaysa gerekmez), ardından `docker compose down`; veritabanı volume'da kalır.

Denemek için arayüzde bu brief'i yazın:

> İstanbul'da son 30 günde sepetine ürün ekleyip satın almayan kullanıcılara, sepetlerini tamamlamaları için ücretsiz kargo fırsatını duyuran samimi bir kampanya hazırla.

Mock modda taze seed'de kitle 291 kişi, SMS 152, e-posta 183 çıkar; seed eskidikçe sayılar düşer ([Bilinen sınırlar](#bilinen-sınırlar), seed maddesi).

### Mock mod ve gerçek anahtar

| | Mock mod (varsayılan) | Claude modu |
|---|---|---|
| Nasıl | Hiçbir şey yapmayın | `.env.example`'ı `.env`'e kopyalayın, `LLM_MODE=claude` ve `ANTHROPIC_API_KEY` verin, `docker compose up` |
| Kural ve içerik | Sabit kural ve sırayla dönen üç hazır metin; gerçek model çağrısı yok | `claude-haiku-5-5`, tamir çağrısı `claude-sonnet-5-5` |
| Hata senaryoları | `LLM_MOCK_SCENARIO` ya da istek başına `X-LLM-Mock-Scenario` header'ı | Header okunmaz |
| Anahtar yoksa | Çalışır | Süreç açık bir hata ile başlamaz, sessizce mock'a düşmez (#60) |

Mock modda sol menüde ürün adının altında "Örnek veri" chip'i durur; üzerine gelince ya da odaklanınca brief'in okunmadığını, hep aynı örnek kuralın geldiğini, içeriğin birkaç hazır metin arasında döndüğünü ve gerçek üretim için anahtar gerektiğini söyler. Claude modunda chip görünmez. Arayüz modu `GET /api/mode`'dan okur. "Yeniden üret" sıradaki hazır metni getirir; kural ve sayılar aynı kalır. Mock cevap, ilerleme durumu görünsün diye bir saniye bekler (`LLM_MOCK_DELAY`; smoke ve e2e'de sıfır).

Denemelerden sonra temiz başlamak için (bütün kampanyaları ve mesajları siler, kullanıcıları taze seed ile yeniden kurar, geri alınamaz):

```bash
make reset-data
```

Gönderim iki modda da mock provider'a gider; gerçek SMS ya da e-posta çıkmaz. Anahtarı yalnız `api` container'ı alır. Ayarlar [.env.example](.env.example) içinde açıklanır.

## Make hedefleri

| Hedef | Ne yapar | Gereken |
|---|---|---|
| `make up` | `docker compose up --build` | Docker, make |
| `make test` | Backend ve frontend testleri, container içinde, yalnız mock LLM | Docker, make |
| `make verify` | Görünmez karakter, repo ve güvenlik testi sayısı kontrolleri, oturum dönüştürücüsünün testleri, gofmt, `go vet`, `go test -race`, frontend typecheck ve testleri, compose config | Docker, Go, Node 24, jq, perl |
| `make smoke` | Api'yi mock modda başlatır, API akışını sözleşmeye göre dener (#67) | Docker, curl, jq |
| `make e2e` | Playwright ile brief'ten `completed`'a kadar tam akış, mock modda (#74) | Docker, Node |
| `make reset-data` | Yerel veritabanındaki bütün kampanyaları ve mesajları siler, kullanıcıları taze seed ile yeniden kurar; geri alınamaz. `make smoke` ve `make e2e` aynı veritabanına kampanya yazar, liste bununla temizlenir | Docker, make |
| `make test-db` | Yalnız test veritabanını başlatır | Docker, make |
| `make ai-sessions` | [ai-sessions/](ai-sessions/README.md) klasörünü yerel Claude Code oturumlarından maskeleyerek yeniden üretir; yalnız yazarın makinesinde çalışır | Node 24 |

`make eval` yok; eval yapılmadı (aşağıya bakın).

## Kısa mimari

| Servis | Görev |
|---|---|
| `postgres` | Uygulama verisi ve gönderim kuyruğu |
| `migrate` | Tek seferlik: migration'lar, veritabanı boşsa seed |
| `api` | Go REST API; aynı süreçte gönderim worker'ı |
| `mock-provider` | SMS ve e-posta provider'ı; ayarlanabilir hata oranı ve gecikme, `Idempotency-Key` ile dedupe |
| `web` | Vue 3 + Vite + TypeScript, nginx ile servis edilir |

```
draft ──segment──▶ audience_ready ──content──▶ content_ready ──approve──▶ sending ──▶ completed | failed
```

- **Kitle.** Claude SQL değil, kapalı bir segment DSL'i üretir. Backend kuralı doğrular ve bağlı parametrelerle SQL'e derler (#5, #43). Geçersizse tek tamir çağrısı yapılır (#24).
- **İçerik.** SMS 160, konu 80 karakter; değişken whitelist'i, yer tutucu ve uydurma link kontrolleri vardır. Hiçbir metin kırpılmaz (#63).
- **Onay.** Tek transaction: kural ve içerik yeniden doğrulanır, izin filtresi uygulanır, her alıcının mesajı render edilip `messages` tablosuna dondurulur (#68, #69). Tablo aynı zamanda kuyruktur (#21).
- **Gönderim.** Kanal başına saniyede en fazla 100 mesaj, retry dahil (ticker 95/s, #30). Alıcı ve kanal başına tek satır; provider'a her denemede aynı `Idempotency-Key` gider (#14). 429 kanalı duraklatır ve deneme sayısını tüketmez (#31).
- **Takip.** Arayüz gönderim sürerken iki saniyede bir sorgular (#18). Kampanya kimliği adreste durur, yenilemede aynı kampanya açılır. "Tümünü gör" en yeni 20 kampanyayı ayrı görünümde açar (#77).
- **Yerleşim.** Üst bar yoktur. Sol menüde üstten alta logo, ürün adı ve "Örnek veri" chip'i, beş adım, son beş kampanya, en altta her zaman görünen tek "Yeni kampanya" tuşu durur. Sağda adımlar ve kaydırınca yerinde kalan özet paneli tek blok olarak ortalanır. Dar ekranda menü sol üstteki tuşla açılır.

### Ekranlar

Hepsi mock modda çekildi ([ayrıntı](docs/screenshots/README.md)): [brief](docs/screenshots/1-brief.png), [kitle](docs/screenshots/2-audience.png), [içerik ve onay](docs/screenshots/3-content-and-approval.png), [gönderim](docs/screenshots/4-sending.png), [tamamlandı](docs/screenshots/5-completed.png). Tasarım turunun kayıtları, bugünkü yerleşimden eskidir: öncesi [docs/before](docs/before), sonrası [docs/after](docs/after), mobil [docs/after-iphone-webkit](docs/after-iphone-webkit).

## Ajanlarla nasıl çalıştım

![AI ile nasıl çalıştım](docs/harness.png)

- **Kararlar dosyada durur, sohbette değil.** Her karar alternatifi ve nedeniyle [DECISIONS.md](DECISIONS.md)'de, plan [docs/plan.md](docs/plan.md)'de, kurallar [CLAUDE.md](CLAUDE.md)'de. Yeni oturum bunlardan başlar (#46).
- **Dilim başına bir oturum** (#35). Başı ve sonu `slice-start` ve `slice-close` skill'leriyle yürür ([.claude/skills](.claude/skills)).
- **Testi kodu yazan oturum yazmaz.** `test-writer` ajanı testleri imzalardan ve davranış listesinden, implementasyon yokken yazar; testler kırmızı başlar (#52). Bazı dilimlerde bu kuraldan istisna yapıldı; istisnalar [docs/plan.md](docs/plan.md)'de yazılı.
- **`reviewer` ajanı salt okur** ve yalnız bulgu raporlar; hangisinin düzeltileceğine insan karar verir (#35, #42). `docs-researcher` dış API şekillerini resmî dokümandan doğrular.
- **Kapılar otomatik.** Her düzenlemeden sonra format hook'u (#50), görev sonunda Stop hook'ta `make verify` (#42), güvenlik testi sayacı (#49), her push'ta CI (#34).
- **Hata derse, ders önleme dönüşür.** [docs/lessons.md](docs/lessons.md)'de her ders, onu artık neyin yakaladığını yazar; `Önlem:` olmayan ders `make verify`'ı kırmızı yapar.
- **İzinler kaza önleyicidir, güvenlik sınırı değil** (#36). Geliştirme mock LLM ile yapıldı; push yalnız insanda.
- **Oturum kayıtları** maskelenmiş halde [ai-sessions/INDEX.md](ai-sessions/INDEX.md)'de; neyin çıkarıldığı [ai-sessions/README.md](ai-sessions/README.md)'de.

## Tasarım yönü

Panelin görünüşü Insider One'ın herkese açık sitesinden okunan değerlere dayanır: krem çalışma alanı, koyu mürdüm sol menü, kırmızı-turuncu vurgu, 16 px kart köşesi. Düğmede vurgunun koyu tonu kullanılır (beyaz yazıyla 5,4:1). Logo, görsel, ikon, metin ve yazı dosyaları alınmadı; yazı tipi açık lisanslı Albert Sans'tır. Bileşenler shadcn-vue ve Tailwind CSS v4 ile kuruldu (#73), ikonlar Phosphor'dur. Ayrıntı: [docs/design-direction.md](docs/design-direction.md).

## Bilinen sınırlar

- **Doğrulama biçimi garanti eder, anlamı etmez** (#62). Model yanlış ama geçerli bir kural yazabilir; kuralı ve üç sayıyı onaydan önce insan kontrol eder. Brief'teki olumsuzluğu yakalayan bekçi kaba bir kelime kontrolüdür (#75).
- **Model denemesi (üç denemelik örnek, #76).** `claude-sonnet-5-5` birincil model olarak gerçek API'de aynı brief'le üç kez denendi (2026-12-03, beklenen 286 kişi, SMS 150, e-posta 179):

  | Deneme | Sonuç |
  |---|---|
  | 1 | 12 saniyede 504 `timeout`, kitle yok |
  | 2 | 234 kişi (SMS 120, e-posta 157) |
  | 3 | 234 kişi (SMS 120, e-posta 157) |

  Üçte sıfır; önceden konan ölçüt üçte üçtü, varsayılan `claude-haiku-5-5` kaldı. Haiku önceki üç denemede bir kez tuttu (234, 286, 378; brief'ler ve prompt sürümleri aynı değil). Üç deneme kanıt değil, örnektir. İki model de "ekleyip satın almayan" ifadesini "hiç satın almamış" diye okuyabilir; bu 52 kişiyi dışarıda bırakır ve otomatik yakalanmaz. Timeout'un nedeni incelenmedi, Haiku'nun bekçiyle birlikte sonucu ölçülmedi.
- **Eval yapılmadı** (#29). `make eval` ve sonuç tablosu yok; `make smoke` akışı dener, model kalitesini ölçmez.
- **Gerçek Safari ve ekran okuyucu denenmedi.**
- **Seed bir günden eskiyse sayılar 291'in altında görünebilir.** Taze seed'de aynı kural ilk gün 291 kişi (152, 183) bulur, ekran görüntüleri de bunu gösterir; bu repodaki 286 (150, 179) ölçümleri bir günden eski bir seed'de alındı. Event zamanları seed anına görelidir ve "son 30 gün" penceresi kayar (#39); `make reset-data` seed'i tazeler.
- `/metrics` yok (D8) ve `/readyz` yalnız veritabanını kontrol eder; #18 daha genişini ister. D8 ve D9 (bağımsız review) [docs/plan.md](docs/plan.md)'de bekliyor.
- Kimlik doğrulama yok, tek kullanıcı varsayılır (#20). Onaylanan gönderim iptal edilemez ya da duraklatılamaz (#17); onaydan sonra geri çekilen izin kuyruktaki mesajı durdurmaz (#69).
- Worker at-least-once'tır; çift gönderimi provider'ın `Idempotency-Key` kontrolü engeller (#70). Mock provider anahtarları bellekte tutar ve restart'ta unutur, 429 üretmez (#72).
- Hız sınırı süreç içidir; birden fazla `api` replikası limiti süreç başına uygular (#15, #22).
- [İkinci modelin (Codex) incelemesinden](ai-sessions/codex-review.md) kalanlar (#78):
  - Onay, ekranda görülen kural sürümüne bağlı değildir; `approve` o anda veritabanında duran kuralı ve içeriği onaylar.
  - Sağlayıcı istemcisi yalnız 200'ü başarı sayar; başka bir 2xx (örneğin 202) geçici hata gibi yeniden denenir ve deneme sayısı dolunca `failed` olur.
  - Mock sağlayıcı, daha önce kabul ettiği bir anahtarda da rastgele hata dönebilir; denemelerin hepsi hata alırsa kabul edilmiş mesaj panelde `failed` görünür.
  - Her zaman doğru olan geçerli bir kural bütün kullanıcıları seçebilir; buna karşı tek engel onaydan önce görülen sayılardır.
  - Aynı telefon iki kullanıcı kaydında olabilir (`phone` tekil değildir) ve o numaraya iki SMS gider.
  - Gelecek tarihli olaylar "son N gün" penceresine girer; pencerenin yalnız alt sınırı vardır.
  - `Retry-After` altmış saniyede kesilir; provider daha uzun beklemesini istese de kanal bir dakika sonra yeniden dener. Aynı partide birden fazla 429 gelirse son yazılan süre geçerlidir; kısa bekleme uzun olanı ezebilir.
- Her kampanya hem SMS hem e-posta olarak gönderilir; brief'te yalnız SMS yazsa bile kanal seçimi yapılmaz.
- E-posta düz metin gider; #13'teki HTML template kurulmadı.
- `api` yeniden yaratılıp adresi değişirse `web` yeniden başlatılana kadar 502 döner.

Kalan küçük maddeler: [docs/plan.md](docs/plan.md).

## İlk ekleyeceklerim

1. **Onayın ekrandaki kural sürümüne bağlanması.** `approve` isteği ekranda görülen kural ve içerik sürümünü taşır; veritabanındaki sürüm farklıysa onay reddedilir.
2. **Kanal seçimi.** Kampanya yalnız SMS, yalnız e-posta ya da ikisi olarak kurulabilir.
3. **Gönderim sonucunun CSV olarak dışa aktarılması.** Alıcı listesi kişisel veridir ve bugün kimlik doğrulama yoktur (#20); önce kimin indirebileceğine dair yetki kararı gerekir.

## Bilinçli kapsam dışı

Öncelik çekirdek akışın sağlamlığıydı (#20).

- **CI: yapıldı.** Yerelde ve CI'da aynı tek komut koşsun ve her dilim aynı kapıdan geçsin diye baştan kuruldu (#34).
- **Zamanlanmış gönderim: yapılmadı.** Onay kitleyi o anda dondurup kampanyayı doğrudan `sending`'e geçirir (#8, #68); zamanlama bunların arasına yeni bir durum ve bekleyen bir tetikleyici isterdi.
- **A/B varyantları: yapılmadı.** Kampanya başına tek içerik satırı vardır (#65); varyant üretimi, onayı ve sayımları çoğaltırdı.
- **Kullanıcının diline göre içerik: yapılmadı.** Kullanıcı verisinde dil alanı yoktur ve içerik kampanya başına tektir (#65).
