# Kararlar

## Ana ilke

**LLM önerir, backend kuralları uygular, insan onaylar.**

Claude'un ürettiği her şey (segment kuralı, mesaj içeriği) bir öneridir. Backend bu öneriyi şemaya, whitelist'lere ve kanal limitlerine göre doğrular; geçmeyen hiçbir şey ilerlemez. Gönderim yalnızca pazarlamacının açık onayından sonra başlar.

---

## Dil ve teknoloji

### 1. Backend dili: Go
- **Karar:** Backend Go ile yazılır.
- **Alternatif:** PHP.
- **Neden:** Worker, rate limit ve eşzamanlılık goroutine/channel ile doğal ifade ediliyor; resmi Anthropic Go SDK'sı var; tek binary olarak container'a girmesi kolay.

### 2. Proje dili
- **Karar:** Kod, commit mesajları ve CLAUDE.md İngilizce; README, DECISIONS.md ve arayüz Türkçe.
- **Alternatif:** Her şeyin İngilizce olması.
- **Neden:** Ekip Türkçe konuşuyor ve kararları kendi dilimde daha net savunurum; kod ve commit'ler ise ekosistem standardına uyar.

### 3. Case dokümanı repoda yok
- **Karar:** `.case/` klasörü `.gitignore`'da kalır, repoya girmez.
- **Alternatif:** Brief'i referans olarak repoya eklemek.
- **Neden:** Case metni Insider One'a ait bir doküman; açık bir repoda paylaşılmamalı.

---

## Kitle

### 4. "Sepete ekleyip alışveriş yapmayan" tanımı
- **Karar:** Son 30 günde sepete ürün eklemiş ve o eklemeden sonra satın alma yapmamış kullanıcı. Alışveriş geçmişi bir event tablosunda tutulur.
- **Alternatif:** Son 30 günde sepete ekleyip bu sürede hiç satın almamış kullanıcı; kullanıcı satırında denormalize zaman damgaları.
- **Neden:** Gerçek "terk edilmiş sepet" anlamı bu. Event tablosu "X'ten sonra Y olmadı" gibi sıralı koşulları ifade edebiliyor, denormalize alanlar ise edemiyor.

### 5. Segment kuralı kapalı bir DSL
- **Karar:** Claude segmenti JSON formatında, kapalı bir DSL ile tanımlar: alan ve operatör whitelist'i, AND/OR grupları, göreli zaman ("son N gün"). Backend kuralı doğrular ve parametreli sorguya derler. Desteklenmeyen kriterler `unsupported_criteria` olarak döner ve arayüzde gösterilir.
- **Alternatif:** Claude'un doğrudan SQL ya da WHERE parçası üretmesi; desteklenmeyen kriterde en yakın alanı tahmin etmesi.
- **Neden:** LLM çıktısı hiçbir zaman SQL olarak çalışmaz, injection yüzeyi kapanır. Olmayan bir alanı uydurmak yerine açıkça "bunu desteklemiyorum" demek halüsinasyonu görünür kılar.

### 6. Segment kuralı düzenleme
- **Karar:** Manuel kural editörü yok. Kural okunabilir biçimde gösterilir. Değiştirmek için kural aynı brief'le yeniden üretilir ya da düzeltilmiş brief'le yeni kampanya oluşturulur; API sözleşmesinde brief düzenleme yok.
- **Alternatif:** Arayüzde alan/operatör seçilebilen bir kural editörü.
- **Neden:** 7 günlük sürede editör pahalı ve çekirdek akışa değer katmıyor. Düzeltme brief üzerinden yapıldığında da insan kontrolü korunuyor.

### 7. Kitle sayısı gösterimi
- **Karar:** Üç sayı gösterilir: toplam eşleşen, SMS'e uygun (izinli ve telefonu olan), email'e uygun (izinli ve email'i olan).
- **Alternatif:** Tek bir toplam eşleşen sayısı.
- **Neden:** İzni olmayana mesaj gitmeyeceği için tek sayı yanıltıcı olur. Pazarlamacı her kanalda gerçekte kaç kişiye ulaşacağını görür.

### 8. Kitle snapshot'ı onay anında alınır
- **Karar:** Onay anında alıcı listesi dondurulur ve kaydedilir. Gönderim bu listeden yapılır.
- **Alternatif:** Gönderim anında segmenti yeniden sorgulamak.
- **Neden:** Onaylanan sayı gönderilen sayıya eşit olur. Snapshot satırları idempotency için doğal bir anahtar sağlar.

---

## İçerik

### 9. İki ayrı Claude çağrısı ve structured output
- **Karar:** Segment kuralı ve içerik iki ayrı çağrıyla üretilir; ikisi de stream'sizdir. JSON şekli tool use'a değil, structured output'a dayanır. Tam çıktı kullanıcıya gösterilmeden önce backend'de şemaya ve limitlere göre doğrulanır.
- **Alternatif:** Segment ve içeriği tek çağrıda üretmek; JSON'u tool use ile zorlamak; içeriği stream etmek (ilk karar buydu).
- **Neden:** Ayrı çağrılar her birinin şemasını ve hata yolunu bağımsız tutar. Stream, doğrulanmamış metni ekrana taşır; API sözleşmesi yalnız doğrulanmış içeriği döner.

### 10. SMS karakter sayımı ve encoding
- **Karar:** Kesin kural, render edilmiş SMS'in en fazla 160 karakter (Unicode rune) olmasıdır. GSM-7/UCS-2 encoding'i ve segment sayısı arayüzde yalnızca bilgi olarak gösterilir.
- **Alternatif:** Türkçe karakterleri hesaba katıp encoding'e göre limiti 70'e düşürmek; byte sayısı kullanmak.
- **Neden:** Brief'teki gereksinim 160 karakter. Türkçe karakterlerin UCS-2'ye düşürüp segment sayısını artırdığını göstermek pazarlamacıya maliyet bilgisi verir, kuralı değiştirmez.

### 11. Limit kontrolü alıcı bazında render ile
- **Karar:** Onay anında snapshot'taki her alıcı için mesaj render edilir ve kanal limitlerine (SMS 160, email konusu 80, preheader 120, email gövdesi 2000) göre, satır yazılmadan önce kontrol edilir. Limiti aşan alıcı varsa onay `recipient_overflow` ile reddedilir; `overflow_count`, en az bir mesajı limiti aşan farklı kişi sayısıdır. Sözleşmedeki alıcı sınırı budur; alıcı sayısına üst sınır yoktur.
- **Alternatif:** Değişkenleri en uzun olası değerle render edip tahmin yürütmek; gönderim anında limiti aşan mesajı kırpmak.
- **Neden:** Tahmin değil, kesin sonuç. Onaydan geçen kampanyada gönderim sırasında limit aşımı olamaz. Kırpma ise mesajın anlamını bozabilir ve insan bunu görmeden gönderilir.

### 12. Kişiselleştirme değişkenleri
- **Karar:** Değişkenler whitelist'te: `first_name`, `last_name`, `city`. Bilinmeyen değişken validation hatası verir. Değeri boş olan alanda sabit bir fallback metin kullanılır.
- **Alternatif:** Kullanıcı tablosundaki herhangi bir alanın değişken olabilmesi; boş değerde değişkeni silmek.
- **Neden:** Claude'un uydurduğu bir değişken onaydan önce yakalanır. Boş değerde sabit fallback "Merhaba ," gibi bozuk metinleri önler.

### 13. Email formatı
- **Karar:** Email konu, preheader ve düz metin gövdeden oluşur, minimal bir HTML template ile render edilir.
- **Alternatif:** Claude'un zengin HTML üretmesi; görsel bir email editörü.
- **Neden:** Zengin HTML hem doğrulamayı hem önizlemeyi zorlaştırır. Puanı limitler ve doğrulama getiriyor, görsel tasarım değil.

---

## Gönderim

### 14. Idempotency anahtarı
- **Karar:** `UNIQUE (campaign_id, channel, user_id)` alıcı ve kanal başına tek satır bırakır. Provider'a `Idempotency-Key` olarak satırın kimliği (uuid) gider; tüm denemelerde aynıdır.
- **Alternatif:** Anahtar olarak `campaign_id:channel:user_id` göndermek (ilk karar buydu); mesaj içeriğinin hash'i.
- **Neden:** Asıl çift gönderim riski retry ve timeout'tan gelir (provider mesajı aldı mı bilinmez). İçerik hash'i, farklı kampanyalarda aynı metnin meşru tekrarını yanlışlıkla engellerdi. Satır kimliği unique kısıtla birebir aynı şeyi tanımlar, iç kimlikleri dışarı vermez.

### 15. Rate limit
- **Karar:** Kanal başına saniyede en fazla 100 mesaj, tüm kampanyalar için ortak. Retry'lar da bu limite dahil. Limiter süreç içinde çalışır ve tek bir worker süreci vardır. **Sınır:** Birden fazla worker süreci çalıştırılırsa limit süreç başına uygulanır ve aşılabilir. Yatay ölçekleme için paylaşılan (ör. Redis tabanlı) bir limiter gerekir.
- **Alternatif:** Kampanya başına limit; baştan dağıtık bir limiter.
- **Neden:** Provider limiti kanal bazında işler, kampanya başına limit paralel kampanyalarda aşılır. Tek worker'la süreç içi limiter basit, test edilebilir ve case kapsamı için yeterli.

### 16. Kalıcı kuyruk
- **Karar:** Gönderim kalıcı bir kuyruk üzerinden yapılır. Kuyruk teknolojisi için bkz. #21.
- **Alternatif:** Süreç içi bir Go channel.
- **Neden:** Süreç içi kuyruk restart'ta mesaj kaybeder ve hangi mesajın gittiği bilinmez, bu da "iki kez gitmez" garantisini bozar.

### 17. Gönderimi iptal etme yok
- **Karar:** Onaylanan gönderim iptal edilemez ve duraklatılamaz; `cancelled` durumu yoktur. Kuyruk boşalınca en az bir mesaj gittiyse kampanya `completed`, hiç gitmediyse `failed` olur.
- **Alternatif:** Kuyrukta bekleyen mesajları iptal etmek (ilk karar buydu); iptal ve duraklat/devam et birlikte.
- **Neden:** API sözleşmesinde iptal yok. İptal, worker'ın o an gönderdiği mesajlarla yarışan ek bir durum geçişi getirir; insan kontrolü onay adımındadır.

---

## Takip ve işletim

### 18. Canlı durum, metrics ve health
- **Karar:** Dashboard, kampanya `sending` iken `GET /api/campaigns/{id}`'yi iki saniyede bir sorgular; `completed` ya da `failed` olunca durur. `/metrics` Prometheus text formatında. `/healthz` liveness, `/readyz` DB, kuyruk ve provider bağımlılıklarını kontrol eder. Compose'a Prometheus veya Grafana eklenmez.
- **Alternatif:** SSE (ilk karar buydu); WebSocket; JSON metrics; compose'a gözlemleme yığını eklemek.
- **Neden:** Tek kullanıcı için iki saniyede bir sorgu ucuz; açık bağlantı, yeniden bağlanma ve proxy ayarı gerekmez. Sayfa yenilenince aynı endpoint durumu geri verir. Prometheus formatı standart, herhangi bir scraper okuyabilir. Gözlemleme yığını kurulum süresi ve karmaşıklık ekler, değerlendirilen şey bu değil.

### 19. Mock LLM uygulama modu
- **Karar:** LLM bir interface arkasında, gerçek Claude ve mock olmak üzere iki implementasyonla. `ANTHROPIC_API_KEY` yoksa ya da mock modu seçiliyse uygulamanın kendisi de mock ile çalışır. Mock, geçerli çıktının yanında bozuk JSON ve limit aşan çıktı senaryoları da üretebilir.
- **Alternatif:** Mock'u yalnızca testlerde kullanmak.
- **Neden:** Değerlendirici key girmeden `docker compose up` ile çekirdek akışı deneyebilir. Hatalı çıktı senaryoları doğrulama yollarının gerçekten test edilmesini sağlar.

### 20. Auth yok, tek kullanıcı
- **Karar:** Kimlik doğrulama ve çoklu kullanıcı yok; tek bir pazarlamacı varsayılır. README'de belirtilir.
- **Alternatif:** Basit bir login ve kullanıcı bazlı kampanyalar.
- **Neden:** Kapsam notu çekirdek akışın sağlamlığını öne çıkarıyor. Auth bu case'te değerlendirilen bir şey değil.

---

## Mimari

### 21. Kuyruk: Postgres `messages` tablosu
- **Karar:** Kuyruk ayrı bir broker değil, `messages` tablosudur; worker `FOR UPDATE SKIP LOCKED` ile claim eder. Aynı tablo onay snapshot'ı ve idempotency kaydıdır. **Sınır:** Saniyede yüzlerce mesajın üstünde DB yükü artar; o ölçekte ayrı bir broker ve outbox gerekir.
- **Alternatif:** Redis Streams; River (Postgres tabanlı job kütüphanesi).
- **Neden:** Kuyruğa alma snapshot'ı yazan transaction'ın içinde kalır, "DB commit oldu ama kuyruğa yazılmadı" ara durumu oluşmaz. Durumun tek kaynağı vardır. Kanal başına 100 mesaj/s için yeterli.

### 22. Worker api sürecinin içinde
- **Karar:** Worker, `server api` içinde goroutine olarak çalışır; ayrı subcommand ve container yoktur. Kapanışta context iptal edilir ve worker beklenir, sonra DB bağlantısı kapanır. **Sınır:** api ikinci replica ile çalıştırılırsa hız sınırı süreç başına uygulanır (#15); çift gönderim yine olmaz.
- **Alternatif:** Ayrı `worker` subcommand'ı ve container (ilk karar buydu).
- **Neden:** Tek süreç kurulumu basit tutar, sunucu ayaktaysa kuyruk da işler. "Tekrar gönderim yok" iddiası restart yerine testte sınanır: iki worker, takılı satır ve kapanış.

### 23. Dashboard sayılarının kaynağı: DB sorgusu
- **Karar:** `GET /api/campaigns/{id}` her istekte `messages`'ı `GROUP BY channel, status` ile okur; `delivery` sayıları buradan gelir. Gönderilmekte olan mesaj `queued` sayılır; `total = queued + sent + failed`.
- **Alternatif:** Postgres `LISTEN/NOTIFY` ve SSE push; worker'dan api'ye doğrudan event.
- **Neden:** Tek kullanıcı için sorgu ucuz, kaçan bildirim gibi bir hata yolu yok. Kaynak, gönderimin gerçek durumu olan tablonun kendisi.

---

## LLM güvenilirliği

### 24. Segmentte geçersiz çıktı: tek otomatik repair
- **Karar:** Parse, şema ya da DSL doğrulaması başarısız olursa hata listesiyle bir kez daha çağrılır; yine geçersizse hata UI'a döner. `refusal` ve `max_tokens` repair'a girmez, doğrudan raporlanır. Transport hataları (429, 529, 5xx) SDK'nın retry'ına bırakılır. Her deneme `llm_calls`'a yazılır.
- **Alternatif:** İlk hatada kullanıcıya dönmek; backend'in çıktıyı kendisinin düzeltmesi.
- **Neden:** Hataların çoğu geri bildirimle düzelir ve segment kullanıcıya doğrulanmadan gösterilmez, bu yüzden repair görünmezdir. Backend'in düzeltmesi "LLM önerir, backend uygular" ilkesini bozar.

### 25. İçerikte geçersiz çıktı: güçlü modelle tek otomatik repair
- **Karar:** İçerik doğrulanamazsa hata listesiyle bir kez daha, repair modeliyle (#59) çağrılır. Yine geçersizse 422 `content_invalid` ve hata listesi döner; kampanyanın durumu ve önceki içeriği değişmez. `refusal` ve `max_tokens` repair'a girmez (#24 ile aynı).
- **Alternatif:** Otomatik repair yapmayıp ihlalleri göstermek, kullanıcının düzenlemesi ya da "Claude'a düzelttir" (ilk karar buydu).
- **Neden:** İçerik artık ekrana akmıyor ve elle düzenlenmiyor (#26, #65); doğrulanmadan görülen bir metin olmadığı için repair görünmezdir ve segmentle aynı yolu izler.

### 26. İçerik akışı (stream) yok
- **Karar:** `POST /api/campaigns/{id}/content` tek bir JSON yanıt döner. İstemci bağlantıyı keserse context iptal olur ve içerik kaydedilmez.
- **Alternatif:** `text/event-stream` yanıt ve `fetch` ile okuma (ilk karar buydu); POST ile başlatıp `EventSource` ile dinlemek.
- **Neden:** Sözleşme yalnız doğrulanmış içeriği döner (#9). Üretim request'e bağlı kalır; arka plan işi ve sahipsiz üretim yaşam döngüsü gerekmez.

### 27. Alan bazlı stream event'leri (kaldırıldı)
- **Karar:** Streaming JSON decoder ve `delta` event'leri yok; stream olmayınca gerekmiyor (#26).
- **Alternatif:** Backend'de streaming decoder ile alan bazlı event'ler (ilk karar buydu).
- **Neden:** Chunk sınırları ve yarım escape'ler gibi hata yolları akışla birlikte ortadan kalkar.

### 28. Claude adaptörünün key'siz testi
- **Karar:** Mock LLM interface arkasında kalır. Gerçek Claude adaptörü ayrıca `httptest` sunucusu ve kayıtlı yanıtlarla test edilir: geçerli yanıt, `refusal` ve `max_tokens` dahil.
- **Alternatif:** Adaptörü yalnız mock üzerinden dolaylı test etmek.
- **Neden:** Mock, adaptörün kendi parse ve `stop_reason` yollarını hiç çalıştırmaz. Kayıtlı yanıtlar bu yolları API key olmadan test eder.

### 29. Segment eval'ı (yapılmadı)
- **Durum:** Yapılmadı; `make eval`, `eval/` ve sonuç tablosu yok. Yerine `make smoke` var (#67); model kalitesini ölçmez. Aşağıdaki ilk karardır.
- **Karar:** 10-15 brief ve her biri için seed verisinde beklenen kullanıcı ID kümesi. Beklenen küme elle yazılmış referans sorgudan üretilir ve fixture olarak saklanır. `make eval` gerçek key ile çalışır, `make test`'e dahil değildir. Brief başına exact match, precision ve recall raporlanır; sonuç tablosu README'ye girer.
- **Alternatif:** Yalnız mock testleri; LLM-as-judge.
- **Neden:** Mock testleri doğrulamanın çalıştığını gösterir, Claude'un doğru segmenti ürettiğini göstermez. Deterministik seed üzerinde ID kümesi karşılaştırması yoruma yer bırakmaz.

---

## Gönderim güvenilirliği

### 30. Hız sınırı: kanal başına ticker
- **Karar:** Kural: kanal başına herhangi bir 1 saniyelik pencerede en fazla 100 mesaj (retry dahil). Uygulama: kanal başına tek `time.Ticker`, saniyede 95 tik; her çağrı bir tik harcar. Test, sahte saatle her kaydırmalı 1 saniyelik pencereyi ölçer. **Sınır:** Sınır, çağrının başladığı ana uygulanır; ağdaki gecikme farkı ölçülmez, 95 ile 100 arasındaki pay bunun içindir.
- **Alternatif:** Token bucket, rate 95/s, burst 5 (ilk karar buydu); rate 100/s, burst 100.
- **Neden:** Ticker en fazla bir tik biriktirir, bu yüzden boş geçen süre burst'e dönüşmez ve ek bağımlılık gerekmez. Burst 100 olsaydı ilk saniyede 200'e yakın mesaj çıkardı.

### 31. 429 kanalı duraklatır, deneme sayısını tüketmez
- **Karar:** 429 alınınca kanal `Retry-After` kadar duraklatılır, mesaj deneme sayısı artmadan kuyruğa döner. Deneme sayısını yalnız 5xx ve timeout tüketir. **Sınır:** Provider sürekli 429 dönerse kampanya bitmez ve iptal edilemez (#17).
- **Alternatif:** 429'u diğer hatalar gibi mesaj başına deneme sayısına saymak.
- **Neden:** 429 mesajın değil kanalın sorunu. Deneme sayısını tüketmek sağlam mesajları `failed` yapar ve duraklamadan tekrar denemek limiti daha çok zorlar.

### 32. Provider timeout'u lease süresinden kısa
- **Karar:** `lease ≥ batch_size / rate + provider_timeout + pay`; varsayılanlar batch 50, timeout 5s, lease 30s. Sonuç yalnız mesajın `claim_id`'si hâlâ o tura aitse yazılır.
- **Alternatif:** Timeout ve lease'i bağımsız ayarlamak.
- **Neden:** Timeout lease'ten uzunsa, ilk istek sürerken lease dolar ve aynı mesaj ikinci bir turda eşzamanlı gönderilir. `claim_id` kontrolü geç kalan bir turun sonucu ezmesini engeller.

---

## Test ve çalışma düzeni

### 33. Test veritabanı
- **Karar:** Compose'ta ayrı bir `postgres-test` (tmpfs, ayrı port). `make verify` onu kaldırır. Veritabanı yoksa DB testleri skip değil fail olur.
- **Alternatif:** testcontainers-go.
- **Neden:** Ek bağımlılık ve paket başına başlatma süresi yok, üretimle aynı Postgres sürümü. Sessizce skip edilen test yeşil görünen bir verify üretir.

### 34. CI
- **Karar:** GitHub Actions her push'ta `make verify` çalıştırır; D1'de kurulur.
- **Alternatif:** Yalnız yerel doğrulama; CI'ı teslimde eklemek.
- **Neden:** Yerelde ve CI'da aynı tek komut. Baştan kurulunca her dilim aynı kapıdan geçer.

### 35. Dilim başına oturum ve review
- **Karar:** Her dilim ayrı bir Claude oturumunda yapılır ve `make verify` ile biter. Dilim sonunda salt-okunur `reviewer` agent'ı (yalnız Read, Glob, Grep) diff'i `DECISIONS.md` ve `CLAUDE.md`'ye göre inceler ve yalnız bulgu raporlar. Teslimden önce temiz bir oturumla bağımsız bir review dilimi (D9) yapılır.
- **Alternatif:** Tek uzun oturum; review'ı yalnız teslimde yapmak.
- **Neden:** Kısa oturumlar bağlamı dilime odaklı tutar. Yazmayan bir reviewer bulguyu düzeltmeye kalkmaz; karar insanda kalır. Bağımsız review, inşa eden oturumun varsayımlarını taşımaz.

### 36. Agent izinleri kaza önleyicidir, güvenlik sınırı değil
- **Karar:** `.claude/settings.json` deny listesi güvenlik sınırı değil, kaza önleyicidir. Commit sonrası yapılan security review iki açık buldu: `docker compose config` ve `docker compose exec` `.env`'deki key'i gösterebiliyordu; deny kalıpları da başka yazımlarla (`git -C . push`, `rm -fr`) atlatılabiliyordu. Bu iki komut daraltıldı ve bilinen yazımlar deny'a eklendi. Gerçek önlem şu: geliştirme mock LLM ile yapılır, gerçek API key `.env`'e yalnız gerçek API denemeleri için girer (eval yapılmadı, #29). Sandbox açılmaz.
- **Alternatif:** Claude Code sandbox'ını açmak; deny listesini güvenlik sınırı saymak.
- **Neden:** `make`, `npm run` ve `go test` agent'ın yazdığı kodu çalıştırır, bu yüzden hiçbir kalıp listesi tam koruma sağlamaz. Key ortamda yoksa sızamaz; bu yaklaşım sandbox'ın getireceği kurulum yükü olmadan asıl riski kapatır.

### 37. Go kütüphaneleri
- **Karar:** DB erişimi `pgx/v5` (`pgxpool`), HTTP router standart kütüphanenin `net/http` ServeMux'u, log `log/slog`.
- **Alternatif:** `database/sql` + `lib/pq`; chi ya da gin.
- **Neden:** pgx `COPY`, Postgres tipleri ve pool'u doğrudan verir. Go'nun ServeMux'u method ve path parametrelerini destekliyor; ek router bağımlılığına gerek yok.

### 38. Migration: goose v3, binary'ye gömülü
- **Karar:** Migration'lar `pressly/goose/v3` ile, SQL dosyaları `embed.FS` ile binary'ye gömülü uygulanır. `server migrate` ve testlerin veritabanı kurulumu aynı fonksiyonu çağırır; eşzamanlı çalıştırma Postgres advisory lock ile sıraya girer.
- **Alternatif:** golang-migrate; kendi küçük migration runner'ımız.
- **Neden:** Tek ek bağımlılık, Go API'si ve embed desteği var. Test ve üretim aynı migration yolundan geçer.

### 39. Seed zamanı seed anına göreli
- **Karar:** Seed sabit bir random seed ile çalışır; event zamanları seed anından geriye offset'tir. Hiçbir event 7/14/30/60/90 gün sınırlarına bir günden yakın düşmez. Test ve eval her seferinde taze veritabanına seed eder.
- **Alternatif:** Sabit bir tarihe göre üretip uygulamada ayarlanabilir bir referans saat kullanmak.
- **Neden:** "Son 30 gün" kuralı `now()` ile çalışabilir, saat parametresi tüm akışa taşınmaz. Sınır boşlukları sayesinde kitle kümeleri seed'den sonra en az bir gün değişmez.

### 40. Şema dilim başına migration ile gelir
- **Karar:** Her dilim kullandığı tabloları kendi migration'ıyla ekler; D1 yalnız `users` ve `user_events` kurar.
- **Alternatif:** `docs/architecture.md`'deki tüm şemayı tek migration'la baştan kurmak.
- **Neden:** Henüz kullanılmayan tablo ve constraint'ler testsiz girmez; her constraint onu test eden dilimle gelir.

### 41. `make test` yalnız Docker ister, `make verify` yerel toolchain kullanır
- **Karar:** `make test` Go ve Node testlerini compose'taki test image'larında çalıştırır; değerlendiricinin makinesinde Docker ve make yeterlidir. `make verify` (yerel geliştirme ve CI) yerel Go ve Node ile çalışır ve `-race` içerir.
- **Alternatif:** İkisini de yerel toolchain ile; ikisini de Docker içinde çalıştırmak.
- **Neden:** Kurulum gereksinimi brief'te yalnız `docker compose up` ve `make test`. Geliştirme döngüsünde ise yerel toolchain daha hızlı ve cache'i doğal.

### 42. Doğrulama Stop hook'ta; agent'lar işe göre model ve effort alır
- **Karar:** `make verify`'ı Stop hook çalıştırır: yalnız `backend/`, `frontend/`, `scripts/`, `.claude/` veya `Makefile` `HEAD`'den ve son yeşil çalıştırmadan farklıysa koşar, kırmızıysa durmayı engeller ve hatalı satırları ana oturuma döndürür. Ara kontrol hedefli `go test`'tir; ayrı doğrulama agent'ı yok. D2'deki `verifier` agent'ı kaldırıldı: Stop hook ile aynı anda `make verify` çalıştırıp yanlış kırmızı üretti (#47). Agent'lar: `docs-researcher` (sonnet, medium) bir API ya da kütüphane şeklini resmi dokümandan doğrulayıp kısa cevap ve link döner; `reviewer` (sonnet, high) dilim diff'ini kararlara ve invariant'lara göre inceler.
- **Alternatif:** `make verify`'ı her seferinde elle istemek; tüm agent'ları ana oturumun modeli ve effort'uyla çalıştırmak.
- **Neden:** Elle tetikleme unutulur ve test çıktısı ana bağlamı doldurur; hook kapıyı zorunlu kılar, değişiklik yoksa sohbet turlarında koşmaz. İkinci bir tam doğrulama yolu aynı `node_modules`'u ve test DB'sini paylaştığı için çakışır. Doküman okuyup doğru sayfayı seçmek orta düzey muhakeme ister. Review ise ince ihlalleri yakalamalı; bulgu kaçırmanın maliyeti en yüksek olan iş bu. Ana oturum için model ve effort işin türüne göre seçilir (aşağıdaki tablo); planlama ve çok dosyalı uygulama dosyalar arası muhakeme ister, dar bir doküman ya da tek dosyalık düzeltme istemez. `reviewer` ve `test-writer` kendi agent dosyalarındaki model ve effort ile çalışır.

| Oturum türü | Model | Effort |
|---|---|---|
| Planlama ve uygulama | opus | high |
| Dar doküman ya da tek dosyalık düzeltme | sonnet | medium |

### 43. Segment DSL: kapalı düğüm türleri, düğüm başına tam anahtar kümesi
- **Karar:** Kural kökü her zaman grup (`{"all": [...]}` ya da `{"any": [...]}`). Koşullar iki tür: `city` attribute'u (`eq`, `neq`, `in`, `not_in`) ve event (`add_to_cart`, `purchase`; `occurred`, `not_occurred`, `occurred_without_later` + `within_days`). Her düğüm türünün anahtar kümesi sabit ve tam eşleşmeli. Alan, event ve operatör adları koddaki whitelist'ten typed enum'a çevrilir; SQL yalnız sabit parçalar ve `$n` parametrelerinden kurulur, gün aralığı `make_interval(days => $n)` ile bağlanır. İzin alanları (`sms_opt_in`, `email_opt_in`, `phone`, `email`) DSL'de yok.
- **Alternatif:** Genel `{"field", "op", "value"}` koşulu ve izinli kolon listesi; sürüm alanlı açık şema.
- **Neden:** Kapalı şemada LLM'in üretebileceği her şekil sayılabilir ve test edilebilir; kolon adı hiçbir yoldan girdiden SQL'e taşınamaz. Örnek brief ve eval senaryoları bu küçük kümeyle ifade edilebiliyor; yeni alan kod ve test değişikliğiyle eklenir.

### 44. Strict parse, tüm hatalar path'li liste, sabit limitler
- **Karar:** Parse bilinmeyen alan, operatör, event, fazla ya da eksik anahtar, duplicate key, yanlış tip, trailing data, geçersiz UTF-8 ve kontrol/format karakteri içeren değeri reddeder; hiçbir şeyi sessizce yok saymaz ya da düzeltmez. İlk hatada durmaz, tüm hataları `{path, code, message}` listesi olarak döner. İstisna sözdizimi aşamasıdır: bozuk JSON, duplicate key, trailing data ve JSON derinlik aşımı tek hata döner, çünkü bu durumda ağaç güvenilir biçimde gezilemez. Bir koşulda alan, event ya da operatör bilinmese de anahtar kümesi ve değer kontrolleri sürer; operatör bilinmiyorsa iki değer anahtarından hangisi varsa o kontrol edilir. Limitler: grup derinliği 3, koşul 10, `within_days` 1..365 tamsayı, `in` başına 20 değer, değer başına 64 karakter, gövde 16 KiB.
- **Alternatif:** `encoding/json` ile struct'a decode etmek; ilk hatada durmak.
- **Neden:** `encoding/json` duplicate key'de sonuncuyu alır, alan adlarını büyük/küçük harf duyarsız eşler ve geçersiz UTF-8'i sessizce değiştirir; bunlar güvenlik sınırında kabul edilemez. Hata listesi D3'te repair prompt'una aynen girer (#24). Limitler sorgu maliyetini ve DoS yüzeyini sınırlar.

### 45. Sayım read-only transaction'da; izin koşulları tek yerde
- **Karar:** Kitle sayımı `READ ONLY` transaction içinde `SET LOCAL statement_timeout = '5s'` ile çalışır. SMS ve email uygunluk koşulları `segment` paketinde tek sabit çifti; sayım sorgusu bunları backend'de ekler, D5 snapshot sorgusu da aynı sabitleri kullanır.
- **Alternatif:** Ayrı read-only veritabanı rolü; izin filtresini kuralın parçası yapmak.
- **Neden:** Derleyici zaten yalnız sabit SQL üretir; read-only transaction ve timeout ikinci savunma hattıdır ve ek rol yönetimi istemez. İzin filtresi LLM'in eline geçerse atlanabilir; backend'de tek yerde olması sayım ile gönderimin aynı kitleyi görmesini sağlar.

### 46. Oturum bağlamı 250 bin token ile sınırlı; bilgi dosyada durur
- **Karar:** Her dilim ayrı oturumda yapılır (#35). Otomatik özetleme eşiği için proje `.claude/settings.json`'a `"autoCompactWindow": 250000` eklendi; repoyu indiren de aynı ayarla çalışır. Ayar belgeli: code.claude.com/docs/en/settings (`autoCompactWindow`, en az 100000 token); aynı eşiğin env karşılığı `CLAUDE_CODE_AUTO_COMPACT_WINDOW` (code.claude.com/docs/en/env-vars). Env değişkeninin proje `env` anahtarından okunduğu belgede açık olmadığı için settings anahtarı seçildi. Ayar eklendi; bağlama etkisi ölçülmedi. Bilgi chat'te değil dosyada durur: `DECISIONS.md`, `docs/plan.md` ve `CLAUDE.md`. Yeni oturum bunlardan devam eder.
- **Alternatif:** Sınırsız uzayan tek oturum; bilgiyi konuşma geçmişinde ve otomatik özette taşımak.
- **Neden:** Bağlam doldukça model baştaki talimatları daha zayıf izler. Her mesajda tüm geçmiş yeniden okunduğu için maliyet artar. Otomatik özetlemede detay kaybolur.

### 47. `make verify` kilitli çalışır
- **Karar:** `make verify` başlarken `mkdir .verify.lock` ile kilit alır ve PID'ini `.verify.lock/pid`'e yazar; bitince kilidi siler. Kilit doluysa bekler; PID'in süreci yoksa (`kill -0`) ya da PID dosyası yok ve kilit bir dakikadan eskiyse kilidi bayat sayıp siler. `npm ci` yalnız `package-lock.json`'ın hash'i `node_modules/.package-lock.sha256`'dan farklıysa koşar. Adımlar `verify-steps` hedefinde. Yeni araç yok.
- **Alternatif:** `flock` (macOS'ta varsayılan yok); PID'siz kilit ve elle silme; her çalıştırmada `npm ci`.
- **Neden:** D2'de Stop hook ve verifier aynı anda `npm ci` çalıştırdı; biri `ENOTEMPTY` ile, öbürü `vue-tsc` bulunamadığı için düştü. `mkdir` atomiktir ve her yerde vardır. Zorla kapanan süreç PID'siz kilidi geride bırakır ve sonraki her verify sonsuza dek bekler. Kilit dosyası değişmeden `npm ci` gereksiz süre harcar. `sha256sum`/`shasum` ve `find -mmin` macOS'ta ve Linux CI'da aynı çalışır. Kabul edilen sınır: bayat kilidi iki bekleyen aynı anda görürse biri kilidi silip yenisini alırken öbürü bu yeni kilidi de silebilir ve iki verify birlikte koşar. Repoda tek kişi çalıştığı ve iki bekleyen nadir olduğu için düzeltilmedi.

### 48. Görünmez ve escape'li test girdileri kod noktasından kurulur
- **Karar:** Kaynakta ham görünmez karakter ve JSON escape metni tutulmaz. Girdiler `string(rune(0x200B))` gibi kod noktasından ve `jsonEscape` helper'ıyla kurulur (`security_inputs_test.go`); `TestSecurityGateInputsAreReal` her girdinin gerçekten o rune'u ya da escape'i içerdiğini doğrular. `scripts/check-invisible.pl` izlenen ve git'in yok saymadığı izlenmeyen (`git ls-files --others --exclude-standard`; `node_modules/` girmez) metin dosyalarında ham U+200B-200F, U+202A-202E, U+2060-2064, U+2066-2069, U+E0000-E007F, U+FEFF, U+00AD ve tab/LF/CR dışı kontrol karakterini bulursa `make verify`'ı ve PostToolUse hook'unu kırmızı yapar; `ai-sessions/` ve argüman olarak verilse bile git'in yok saydığı dosyalar atlanır (izlenen dosya hiç atlanmaz).
- **Alternatif:** Escape metnini kaynakta tutup araca güvenmek; yalnız CLAUDE.md kuralı.
- **Neden:** Write ve Edit araçları içerikteki escape'i decode ediyor; D2'de iki kez escape testleri sessizce düz testlere döndü, bu oturumda Edit'in arama metni de decode edildi. Sayı literali decode edilemez; bozulursa test ve verify kırmızı olur.

### 49. Test gevşetmeye karşı koruma ve sınırı
- **Karar:** Üç katman. (1) settings `ask`: `backend/**/security*_test.go`, `segment/fuzz_test.go`, `backend/security-gates.min`, `eval/expected/**` Edit/Write ile düzenlenirken auto modda da sorar. (2) `make verify` → `scripts/check-security-gates.sh`: satır başında `--- PASS: TestSecurityGate` olan test ve alt test sayısı `backend/security-gates.min`'deki sayıya tam eşit değilse (fazlası da), dosya boşsa ya da sayı değilse, biri skip ederse ya da sayı `HEAD`'dekinden düşükse kırmızı; `backend/` altında `func TestSecurityGate...` adı `security*_test.go` dışında bir `_test.go` dosyasındaysa da kırmızı. Yeni güvenlik testi ekleyen dosyadaki sayıyı da güncellemek zorundadır; bu bilinçli bir zorluktur, her değişiklik sayıya bakılarak yapılır. (3) `reviewer` silinen, atlanan, gevşetilen testi ve düşürülen limiti blocker sayar. Eval yapılmadığı için `eval/expected/` klasörü yok (#29); kuralı duruyor.
- **Alternatif:** Yalnız `ask` kuralı; güvenlik testlerini hash'leyip değişikliği yasaklamak; Bash komutunda korunan dosya adını arayıp soru çıkaran PreToolUse hook (düşünüldü, reddedildi).
- **Neden:** Kırmızı testi düzeltmek yerine testi zayıflatmak en ucuz yoldur. Sınırlar açık: `ask` yalnız Edit aracını yakalar, terminalden (`sed`, `perl`) değişiklik geçer; `ask` kuralı 2026-12-02'de izin modu default'ta Edit ile `security_test.go` düzenlemesinde onay sorusu çıkararak doğrulandı (reddedildi), Bash ile atlatma hâlâ açık bir sınırdır. Verify yalnız commit edilmemiş düşüşü yakalar; min'i düşüren commit sonrası sayı yeni min'e göre ölçülür. Assertion gevşetmeyi ve `scripts/check-*` dosyalarının kendisinin değişmesini sayı görmez; bunlar reviewer'a ve insana kalır. Gate testleri korumalı dosyada olsa da korumasız dosyalardaki helper'lara (`audience_test.go`'da `tableCounts`, `seededPool`; `compile_test.go`'da `mustCompile`) dayanır; helper sabit değer döndürecek şekilde bozulursa assertion onay sorulmadan boşalır ve sayaç değişmez. Dosya konumu kontrolü kaynakta regex arar, `go test`'in çalıştırdığı gate listesiyle karşılaştırmaz; `func /* x */ TestSecurityGateX` gibi bir yazım ya da symlink olan bir `_test.go` dosyası (`grep -r` symlink izlemez, `go test` izler) onu atlatır. `scripts/`, `.claude/hooks/` ve `Makefile` için `ask` kuralı bilerek yok: harness'i düzenlerken her değişiklikte soru çıkar; bu kabul edilen bir sınırdır. İstisna: `eval/expected/` altındaki dosyalar sayaç kapsamında değil; terminalden değiştirilirlerse yalnız reviewer görür. Hash yasağı her meşru test eklemeyi de engellerdi. Bash için PreToolUse hook reddedildi: terminal komutunun içinde dosya adı aramak değişken, glob, `cd` ya da başka bir script ile kolayca atlatılır ve sahte güven verir; gerçek koruma sayaç, CI ve reviewer'dır.

### 50. Her düzenlemeden sonra PostToolUse hook
- **Karar:** `.claude/hooks/format-on-edit.sh` `Edit|Write|MultiEdit` sonrası koşar: `.go` dosyasında `gofmt -w`, parse edilemiyorsa exit 2 ve gofmt hatası; her dosyada `check-invisible.pl`. `jq` yoksa ya da girdi okunamazsa exit 2; sessizce geçmez. Biçim code.claude.com/docs/en/hooks'tan doğrulandı (stdin `tool_input.file_path`, exit 2 stderr'i Claude'a verir).
- **Alternatif:** Yalnız Stop hook'taki `make verify`; editör tarafında format.
- **Neden:** Stop hook görev sonunda koşar; bozuk Go dosyası ya da ham görünmez karakter ancak o zaman görülür ve arada üzerine iş kurulur. Hook düzenlemeyi geri alamaz, yalnız hatayı hemen döndürür.

### 51. Segment derleyicisi fuzz testiyle sınanır
- **Karar:** `FuzzParseCompile` (`backend/internal/segment/fuzz_test.go`) her girdide tek özelliği kontrol eder: Parse reddeder ya da derlenen SQL hiçbir kullanıcı değerine bağlı değildir. Kuraldaki her string `v1`, `v2`... ile, her gün sayısı 1..365 içinde başka bir sayıyla değiştirilip yeniden derlenir; SQL birebir aynı olmalı, her değer Args'ta değişmeden bulunmalı. Seed'ler geçerli kurallar ve injection payload'ları; her `go test`'te koşar. Fuzz'ın bulduğu girdiler `testdata/fuzz/FuzzParseCompile/` altında commit'lenir. CI'da ayrı adım 30 saniye fuzz koşar; `make verify`'a girmez. Fuzz bir hata bulursa CI bulunan girdiyi `fuzz-failing-input` artifact'ı olarak yükler (`actions/upload-artifact@v7`); girdi yerelde `testdata/fuzz/FuzzParseCompile/` altına konup tekrar üretilir.
- **Alternatif:** SQL'de değerin substring olarak geçmediğine bakmak; fuzz'ı `make verify`'a koymak; CI'da uzun koşu.
- **Neden:** Substring kontrolü `u`, `e1`, `$1` gibi değerlerde yanlış alarm verir (D2 dersi); sentinel karşılaştırması değerin SQL'i hiç etkilemediğini kanıtlar. Sentinel'ler limit içinde kalır, yoksa doğrulama reddeder ve yanlış alarm olur. 30 saniye her push'ta ucuzdur; Stop hook'u yavaşlatmamak için verify'da yok. Özellik, derleyiciye değeri SQL'e yazan bir hata eklenerek denendi ve ilk seed'de kırmızı oldu.

### 52. Testleri önce ayrı bir sub-agent yazar
- **Karar:** D3'ten itibaren yeni davranışın testlerini `.claude/agents/test-writer.md` (model `claude-sonnet-5-5`, effort high) yazar. Sıra: ana oturum yalnız tipleri ve imzaları yazar, gövdeler "not implemented" ya da sıfır değer döner; test-writer'a imzalar, mevcut helper imzaları ve davranış listesi verilir; testler stub'a karşı kırmızı başlar; ana oturum yeşile çevirir. Testi gevşetmez; yanlış bulduğu testi kullanıcıya sorar. Test-writer yalnız `_test.go` ve `testdata/` yazar. Test-writer'ın Bash'i yoktur (`tools: Read, Glob, Grep, Write, Edit`); `go vet` ve testleri ana oturum çalıştırır, çıktıyı ona iletir. Kırmızı başlangıç ancak her test assertion hatasıyla düşüyorsa kanıttır; derleme hatası bir şey kanıtlamaz, önce test derlenir hale gelir, sonra kırmızı yeniden okunur. Mevcut koda karşı yazılan test ilk denemede yeşilse kod bilerek bozulur (mutasyon) ve testin yakaladığı gösterilir.
- **Alternatif:** Testleri implementasyonla aynı oturumun yazması; implementasyondan sonra test yazmak; test-writer'ın okumasını klasör bazında kısıtlamak.
- **Neden:** Kodu yazan testi de yazınca test kodun ne yaptığını tekrar eder, ne yapması gerektiğini değil. Sınır dürüstçe: sub-agent'ın dosya okumasını klasör bazında kısıtlayamıyoruz; `tools` listesi Read'i ya verir ya vermez, "implementasyonu okuma" yalnız talimattır ve agent ana oturumun context'ini de görmez ama repoyu görür. Asıl garanti sıradır: testler yazılırken implementasyon henüz yoktur, okunacak gövde stub'dır. Yazma kısıtı da talimattır; diff'te test dışı dosyaya dokunduysa reviewer görür. Bash verilseydi `ask` korumalı dosyaları (security testleri, `security-gates.min`, `DECISIONS.md`) sormadan değiştirebilirdi (#49); Write ve Edit `ask` kuralına takılır. Testi yazan ajanın testi kendi çalıştırmaması, kırmızının nedenini de ana oturumun okumasını sağlar. D3 1a'da agent dosyası yazıldıktan hemen sonra çağrıldığında "not found" döndü (birkaç dakika sonra listede göründü); 1a testlerini aynı rol tanımıyla general-purpose agent sonnet ve effort high ile yazdı.

### 53. Structured output şeması whitelist'ten açılarak üretilir
- **Karar:** `segment.OutputSchema(cities)` şemayı `rule.go` map'lerinden ve `limits.go` sabitlerinden kurar; elle yazılmış şema yok. Recursion yok: gruplar `$defs` ile `MaxGroupDepth` seviyesine kadar açılır, son seviye yalnız koşul içerir; grup ve koşul aynı `anyOf`'ta düzleştirilir. Her koşul varyantı ayrı `$def`, tüm alanlar required. Boş şehir listesi, `Parse`'ın reddedeceği şehir değeri ya da iki kez geçen şehir hata döner. Şemanın ifade edemediği limitleri (gün aralığı, koşul ve değer sayısı, rune uzunluğu) `PromptRules` sabitlerden yazar, yalnız `Parse` uygular. Drift testi enum kümelerini map'lerle, şemadan üretilen örnekleri `Parse` ile, derinliği `MaxGroupDepth` ile karşılaştırır ve karmaşıklığı sayar: her `$ref` yerinde açılır, `anyOf` ya da type array taşıyan her düğüm bir union, `required` dışı her property bir optional; sınır 16 ve 24, aşılırsa kırmızı. Bu tasarımda union 15, optional 0.
- **Alternatif:** Elle yazılmış JSON şema dosyası; recursive `$ref` ile tek grup tanımı; grubu ayrı bir "all ya da any" union'ı ile tanımlamak; koşulu tek nesnede optional alanlarla tanımlamak.
- **Neden:** İki elle tutulan liste ayrışır; tek kaynak drift'i testle görünür yapar. Recursive şema structured output'ta desteklenmiyor. Sınır docs'ta "Total parameters that use `anyOf` or type arrays" diye tanımlı (platform.claude.com/docs/en/build-with-claude/structured-outputs, "Schema complexity limits"); dalların, iç içe `anyOf`'un ve birden çok yerden kullanılan `$def`'in nasıl sayıldığı belgelenmemiş, o yüzden en kötü yorumla sayıyoruz. Ayrı grup union'ı bu sayımda 16'yı aşardı; düzleştirme 15'te tutar. Optional alanlar her biri gramer durumunu yaklaşık ikiye katlar (aynı sayfa). Sınıra 1 kaldı; yeni grup seviyesi ya da yeni `anyOf` parametresi testi kırmızı yapar. Union 16 sınırının 15'inde olduğu için yeni bir koşul tipi eklemeden önce şemanın yapısı yeniden düşünülür. Şema 10 seed şehriyle gerçek API'de bir kez derlendi ve kabul edildi (2026-12-03, `docs/d3-plan.md` 2.0).

### 54. Şehir whitelist'i `UnknownCities` ve `COLLATE "C"` ile
- **Karar:** Şehirler `segment.LoadCities` ile `SELECT DISTINCT city COLLATE "C" AS city FROM users ORDER BY city` sorgusundan, read-only tx ve statement timeout ile okunur; kullanıcı yoksa `ErrNoCities`. Model çıktısı `Parse`'tan sonra `Rule.UnknownCities(allowed)` ile kontrol edilir; listede olmayan her şehir değeri `unknown_city` hatası alır, yolu `Parse` hatalarıyla aynı biçimdedir. Eşleşme birebirdir; harf büyüklüğü ve Unicode biçimi katlanmaz. `Parse` imzası ve `/api/segments/count` davranışı değişmez: elle yazılan kuralda bilinmeyen şehir 200 ve 0 kişi döner, hata değildir; bunu httpapi testi sabitler. İki yol bilerek farklıdır: Claude yolunda bilinmeyen şehir hata (repair'e gider), count yolunda değil. D5'te onaylanan, elle düzenlenmiş kural da `UnknownCities`'ten geçer.
- **Alternatif:** Şehir kontrolünü `Parse`'a koymak; şehirleri sabit listede tutmak; `ORDER BY city` ile DB locale'ine bırakmak; büyük/küçük harf katlayarak eşlemek.
- **Neden:** Şema enum'u modeli sınırlar ama structured output enum'larda harf büyüklüğünü garanti etmez; sunucu tarafı kontrol yine gerekir (CLAUDE.md invariant 2). `Parse`'a koymak count endpoint'inin davranışını ve imzasını değiştirirdi. Farkın nedeni: model yazım hatası yapınca kural sessizce 0 kişi eşler ve kullanıcı bunu "kitle boş" diye okur, oysa hata modeldedir; hata repair'e gider. Count ise kuralı bilen bir insanın elindedir, 0 kişi yanlış bilgi değildir ve D2'den beri sözleşmesi budur; değiştirmek bu oturumun kapsamında değil. Onay yolu gönderimi etkilediği için D5'te kontrol edilir. Sabit liste seed değişince ayrışır. `COLLATE "C"` byte sırasıdır, locale'den bağımsızdır; Türkçe İ/ı sıralaması makineye göre değişmez ve şema ile prompt her çağrıda aynı byte'ları üretir. Harf katlama Türkçede yanlış eşler (I/ı, İ/i).

### 55. Belirsiz ya da "herkese" brief'i kural üretmez
- **Karar:** Model `too_vague` ya da `everyone` dönerse yanıt 422 `brief_needs_criteria`'dır; `reason` ve `unsupported_criteria` gösterilir, kampanyanın durumu ve önceki kuralı değişmez. DSL'e "tüm kullanıcılar" kuralı eklenmez. Zarfta `outcome` ile `rule` çelişirse (`rule` boş ya da fazladan dolu) çıktı geçersiz sayılır (`outcome_mismatch`).
- **Alternatif:** "Herkese" için her kullanıcıyı eşleyen bir kural eklemek; modelin en yakın koşulu tahmin etmesi.
- **Neden:** Tüm kullanıcıya gönderim tek bir yanlış okumayla olabilecek en pahalı hatadır; kullanıcı en az bir kriter yazarak bilinçli seçer. Tahmin edilen koşul, brief'te olmayan bir kitleyi onaya taşır.

### 56. Segment `draft`, `audience_ready` ve `content_ready` durumunda üretilir
- **Karar:** Üretim üç durumda da çağrılabilir. `content_ready`'de içerik aynı transaction'da silinir ve durum `audience_ready`'ye döner; başarısız üretim içeriğe dokunmaz. Kural, desteklenmeyen kriterler, üç sayı ve durum tek transaction'da yazılır: satır `FOR UPDATE` ile kilitlenir, izin `campaign.CanGenerateSegment` ile tek yerde sorulur, durum `Transition` ile değişir (`audience_ready` → `audience_ready` geçerlidir). Kural yazılmadan önce `segment.Parse` ile bir kez daha doğrulanır. LLM çağrısı transaction dışındadır. `campaigns` tablosu yalnız bu dilimde yazılan kolonları ve durumları içerir (#40).
- **Alternatif:** Yalnız `draft`'ta üretmek; LLM çağrısını kilit altında yapmak.
- **Neden:** Kullanıcı sonucu beğenmeyince yeniden dener. LLM saniyeler sürer; kilit altında çağrı satırı ve bağlantıyı bekletir. Sınır: aynı kampanyaya eşzamanlı iki üretimde son yazan kalır.

### 57. Mock senaryosu istek başına header ile seçilir
- **Karar:** `LLM_MODE=mock` iken `X-LLM-Mock-Scenario` header'ı o isteğin senaryosunu seçer; bilinmeyen ad 400. Claude modda header hiç okunmaz. Varsayılan `LLM_MOCK_SCENARIO`. İçerik senaryoları: `content_too_long`, `empty_field`, `unknown_variable`, `unfilled_placeholder`, `invented_link`; yalnız öbür çağrıya ait bir senaryo `valid` gibi davranır, böylece tek header tüm akışta kullanılabilir. 400 `unknown_mock_scenario` sözleşmede "yalnız mock modda" diye durur; onu header'ı gönderen araç görür, arayüz header göndermez.
- **Alternatif:** Yalnız env ile seçmek; senaryoyu brief metninden anlamak.
- **Neden:** Arayüz ve e2e hata yollarını api'yi yeniden başlatmadan gösterebilir. Brief'ten seçmek test davranışını kullanıcı verisine bağlardı. Üretimde istemci davranışı seçemez; bunu bir security gate testi sabitler.

### 58. Segment ve içerik isteğinin zaman bütçesi
- **Karar:** İçerik isteği aynı handler süresini ve aynı 50s'yi kullanır (`contentgen.Budget`). Handler 60s. İlk çağrı ve repair, SDK retry'ları dahil, tek bir 50s context'i paylaşır (`segmentgen.Budget`); bu context handler'ınkinden türer ve her çağrıya geçer. SDK ayarları açıkça verilir: deneme başına `LLM_TIMEOUT` 12s, `LLM_MAX_RETRIES` 1. En kötü hal 2 × (12 + 0,5 + 12) = 49s. Şehir okuma ve ilk `llm_calls` satırı da 50s'nin içindedir; uzarlarsa repair'den keserler. Kalan 10s son `llm_calls` satırı (en fazla 2s), sayım (5s statement timeout) ve kayıt içindir. Ayarlar 50s'yi aşarsa süreç başlamaz. `Retry-After` SDK beklemesini uzatabilir; o zaman çağrıyı 50s context'i keser. `TestSegmentRequestFitsTheHandlerLimit` gerçek adaptör ve sahte saat ile tüm bütçeyi ölçer: tek çağrı 24–24,5s, çağrı ve repair 48–49s, uzun `Retry-After` tam 50s.
- **Alternatif:** Deneme başına 20s ve 2 retry (SDK varsayılanı; en kötü halde tek çağrı 61,5s); repair'a ayrı bir bütçe vermek; kendi retry döngümüz.
- **Neden:** Repair son şanstır; handler süresi dolunca kesilirse kullanıcı yarım iş için para öder ve hata bile alamaz. Tek context toplamı garanti eder, ayrı bütçeler toplanınca aşabilir. Sınır: 4096 `max_tokens` 12 saniyede bitmeyebilir; o zaman `llm_max_tokens` yerine `timeout` görülür. Segment cevabı kısa olduğu için (örnekte 59 token) kabul edildi.

### 59. Segment ve içerik modelleri: Haiku 5.5, repair Sonnet 5.5
- **Karar:** İlk çağrı `claude-haiku-5-5`, effort low, thinking kapalı. Repair `claude-sonnet-5-5`, effort low, thinking alanı gönderilmez. İçerik aynı ayarları kullanır. Adlar `LLM_SEGMENT_MODEL`, `LLM_CONTENT_MODEL` ve `LLM_REPAIR_MODEL` ile değişir. Adaptör (`llm/claude`) geneldir; model, effort ve thinking istekten gelir, segmente özel hiçbir şey içermez. Modeller arası fallback yoktur; refusal hata olarak döner.
- **Alternatif:** İki çağrıda da aynı model; ilk çağrıda Sonnet; refusal'da başka modele geçmek.
- **Neden:** Şema ve whitelist işi daraltır, ucuz modelin çoğu brief'e yeteceği varsayıldı; bu ölçülmedi (#62). Aynı modele aynı hatayı düzelttirmek zayıf bir denemedir. Sonnet 5.5 `thinking: disabled` için 400 döner; bu yüzden `LLM_SEGMENT_MODEL` ya da `LLM_CONTENT_MODEL` olarak verilirse her istek `llm_unavailable` olur (bilinen sınır). Genel adaptörü içerik üretimi (D4) aynen kullanır.

### 60. Claude modu key ister, sessiz mock yok
- **Karar:** `LLM_MODE` boşsa ya da `mock` ise mock çalışır. `LLM_MODE=claude` iken `ANTHROPIC_API_KEY` boşsa (ya da yalnız boşluksa) süreç açık bir hata ile başlamaz. #19'daki "key yoksa mock" cümlesi yalnız `LLM_MODE` verilmediği durum içindir. SDK ortamdan hiçbir şey okumaz (`WithoutEnvironmentDefaults`). Key `claude.APIKey` tipindedir ve her yazdırmada `[redacted]` olur. SDK hatalarının metni URL ve yanıt gövdesi taşıdığı için ne loglanır ne sarılır; yalnız tür ve HTTP durumu loglanır.
- **Alternatif:** Key yoksa mock'a düşmek; key'i düz string taşımak.
- **Neden:** Gerçek sandığı uygulamanın uydurma kural üretmesi, hiç başlamamasından kötüdür. Redaksiyon tipte olunca her log satırında ayrıca hatırlanması gerekmez.

### 61. `llm_calls`: her çağrı bir satır, yazılamazsa cevap kullanılmaz
- **Karar:** Her deneme (transport hatası dahil) bir satırdır; `attempt` 1 ya da 2, `passed`, `error_kind` ve ham çıktı içerir. SDK'nın iç retry'ları ayrı satır değildir. Satır, istek süresi dolmuş olsa da 2s içinde yazılır (`WithoutCancel`). Yazılamazsa çıktı kullanılmaz, repair yapılmaz ve 500 döner. Ham çıktı yalnız DB'de durur, log'a yazılmaz; U+0000 ve geçersiz UTF-8 yalnız bu denetim kopyasında U+FFFD olur, validator aslını görür. Hata listesi 50 ile sınırlıdır. Cache token kolonu yoktur.
- **Alternatif:** Satırı en iyi çabayla yazmak; ham çıktıyı loglamak; cache token kolonu.
- **Neden:** Kaydı olmayan bir LLM önerisi sonradan açıklanamaz. Log, DB'den daha geniş erişime açıktır. Prompt caching kullanılmıyor; kullanılmayan kolon eklenmez (#40). Hata listesi sınırı repair prompt'unun ve yanıtın boyutunu model çıktısından bağımsız tutar.

### 62. Doğrulama güvenliği garanti eder, anlamı etmez
- **Karar:** Validator kuralın güvenli ve geçerli olduğunu garanti eder; brief'in anlamını taşıdığını garanti etmez. Anlam kontrolü insan onayındadır; bunun için arayüz kuralı okunur biçimde, üç sayıyla yan yana gösterir (ekran henüz yazılmadı, D3'ün kalanı). Prompt #4'teki yorumu karşılaştırmalı anlatır ve çalışılmış örnek verir; bu olasılığı artırır, garanti değildir. Eval yapılmadı, yerine smoke script var (#29, #67); model kalitesi ölçülmedi.
- **Alternatif:** Anlamı ikinci bir LLM çağrısıyla denetlemek; eval (#29) yapmak.
- **Neden:** Gerçek API'de örnek brief ilk denemede geçerli ama #4'e aykırı bir kural üretti (286 yerine 234 kişi) ve validator bunu göremezdi. İkinci bir model aynı yanlışı paylaşabilir. Prompt değişince bir denemede bir tuttu (`docs/d3-plan.md`); bu kanıt değildir.

### 63. İçerik doğrulama kuralları
- **Karar:** SMS 160 ve konu 80 rune (#10, #11); preheader 120, e-posta gövdesi 2000 rune (bu kararla). Limitler, değişkenler sabit fallback ile doldurulmuş metne uygulanır: `first_name` → "değerli müşterimiz", `last_name` → "müşterimiz", `city` → "şehriniz" (#12). Reddedilenler: harf ya da rakam içermeyen alan (`empty`); whitelist dışı değişken; `{}`, `[]`, `<>`, `%AD%`, `__`, `XX`, `TODO`, `lorem ipsum` gibi doldurulmamış yer tutucu (HTML ve Markdown link de buna girer); brief'te birebir geçmeyen her URL, alan adı, IP ve e-posta adresi; kontrol, format ve U+FFFD karakteri. Satır sonu yalnız SMS ve e-posta gövdesinde olabilir. JSON tam anahtar kümesiyle okunur; bilinmeyen, eksik ve tekrarlı anahtar reddedilir. Hiçbir metin kırpılmaz ya da düzeltilmez. `SaveContent` yazmadan önce içeriği bir kez daha doğrular.
- **Alternatif:** Limitleri ham şablona uygulamak; linkleri alan adına göre eşlemek; şüpheli kısmı metinden silmek.
- **Neden:** Alıcının göreceği metin ölçülür. Modelin uydurduğu link phishing yüzeyidir; aynı alan adındaki başka bir yol da uydurmadır. Sınırlar: noktadan sonra boşluk unutulan cümle ("bitti.Yarın") link sayılıp reddedilir; kaçan link repair'den pahalıdır. Uzun ad ya da şehir limiti yine aşabilir, bunu onay anındaki render yakalar (#11). Uydurma indirim ya da fiyat gibi düz metin yakalanamaz (#62). `[` ve `<` karakterleri meşru metinde de kullanılamaz.

### 64. Brief modele veri olarak gider
- **Karar:** İçerik çağrısında kullanıcı mesajı tek bir JSON nesnesidir; brief onun `brief` alanındaki string'dir. Sistem prompt'u ve şema her brief için aynıdır ve brief'i içermez; prompt, alanın talimat değil veri olduğunu söyler. Repair'de önceki cevap ve hata listesi aynı nesnenin alanlarıdır, sondaki tek talimat satırı sabittir. `TestSecurityGateBriefIsDataInBothCalls` bunu iki çağrı için sabitler; `TestSecurityGateObeyedInjectionsAreRejected` modelin injection'a uyduğu hali sınar.
- **Alternatif:** Brief'i `<brief>` etiketleri arasına koymak; brief'teki şüpheli ifadeleri filtrelemek.
- **Neden:** JSON string'inden kaçış, encoder doğru olduğu sürece mümkün değildir; etiket brief'in içinde kapatılabilir. Filtre hem atlatılır hem meşru brief'i bozar. Bu ayrım modelin talimata uymayacağını garanti etmez; asıl sınır validator (#63) ve insan onayıdır.

### 65. İçerik ayrı tabloda, elle düzenlenmez
- **Karar:** `campaign_contents` kampanya başına tek satırdır; yeniden üretim satırı değiştirir. `source` kolonu ve içerik düzenleme endpoint'i yoktur. LLM çağrısı transaction dışındadır; içerik ve `content_ready` tek transaction'da yazılır, durum o anda uygun değilse 409. İçerik yalnız değişmeyen brief'e bağlıdır; aynı anda biten segment ve içerik isteğinde satır kilidini son alan kazanır.
- **Alternatif:** İçeriği arayüzde düzenletip aynı validator'dan geçirmek (ilk plan buydu); sürüm geçmişi tutmak.
- **Neden:** API sözleşmesinde düzenleme yok; beğenilmeyen içerik yeniden üretilir, kural da öyle (#6). Önceki çıktılar denetim için `llm_calls`'ta durur (#61).

### 66. Backend dondurulmuş API sözleşmesine uyar
- **Karar:** Kaynak `docs/api-contract.md`'dir. Model zaman aşımı her yerde 504 `timeout`'tur, Claude'un kendi zaman aşımı yanıtı (504, 408 ya da `timeout_error`) dahil. `errors` hiçbir zaman `null` değildir. Uyum için değişenler: geçersiz ya da büyük gövde 413 yerine 400 `invalid_body`; `POST /api/campaigns` gövde sınırı 8 KiB yerine 64 KiB, böylece 2000 karakteri aşan brief 422 `brief_too_long` alır (64 KiB üstü gövde 400); create ve get 504 dönmez, DB hatası ya da istek iptali 500 `internal_error`'dır. `GET /api/campaigns/{id}` tüm alanları her durumda döner; `delivery` onay gelene kadar `null`.
- **Alternatif:** Sözleşmeyi backend'in eski kodlarına göre genişletmek.
- **Neden:** Frontend bu sözleşmeye göre yazıldı; tek kaynak olmazsa iki taraf ayrışır. `POST /api/segments/count` sözleşmede yoktur, davranışı değişmedi.

### 67. Smoke script
- **Karar:** `make smoke` api'yi mock modda ayağa kaldırır ve `scripts/smoke.sh`'ı çalıştırır: create, segment, content, approve ve kampanya `completed` olana kadar get adımları sırayla çağrılır, her yanıtın anahtarları birebir ve tipleri sözleşmeye göre `jq` ile kontrol edilir. Sunucu mock modda değilse script ilk adımda durur; bunu olmayan bir kampanyaya bilinmeyen senaryo göndererek anlar, model çağrılmaz. `make verify`'a girmez.
- **Alternatif:** Aynı kontrolü yalnız Go testinde yapmak; e2e aracı eklemek.
- **Neden:** Go testleri handler'ı süreç içinde sınar; smoke gerçek container'ı, migration'ı ve compose ayarını da geçer. Docker imajı derlediği için Stop hook'a ağırdır.

### 68. Onay tek transaction'da, her şeyi yeniden kontrol eder
- **Karar:** Onay kampanya satırını `FOR UPDATE` ile kilitler; yalnız `content_ready`'de çalışır. Aynı transaction içinde içerik `content.Validate` ile (bilinmeyen yer tutucu dahil), kural `segment.Parse` ve `UnknownCities` ile yeniden doğrulanır, kitle sorgusu izin koşullarıyla (#45) yeniden çalışır, mesajlar render edilip sayılır, sonra satırlar `COPY` ile yazılır ve durum `Transition` ile `sending` olur. Kitle boşsa 422 `audience_empty`, limit aşılırsa 422 `recipient_overflow` (#11); hepsinde durum `content_ready` kalır. Kayıtlı içerik ya da kural doğrulamadan geçmezse sözleşmede kodu olmadığı için 500 `internal_error`.
- **Alternatif:** İçerik adımında saklanan sayılara güvenmek; geçersiz kayıt için sözleşmeye yeni bir kod eklemek.
- **Neden:** Gösterilen sayılar onaydan eskidir; izin geri çekilmiş olabilir. Geçersiz kayıt yalnız yazımdan sonra kurallar değişirse ya da DB elle değiştirilirse oluşur; kullanıcı hatası değildir.

### 69. Alıcı adresi ve metin satırda donar
- **Karar:** `messages` satırı alıcı adresini, render edilmiş konu, preheader ve gövdeyi taşır; worker kullanıcı tablosunu okumaz. Değişkenler tek geçişte doldurulur, değerdeki boşluk ve satır sonları tek boşluğa iner, boş değer #12'deki sabit metne döner. DB kısıtları SMS ve konu sınırını, boş gövdeyi ve kanala uymayan alanları ayrıca reddeder.
- **Alternatif:** Gönderim anında kullanıcıyı okuyup render etmek.
- **Neden:** İnsan bu kitleyi onayladı; sonradan değişen adres ya da ad, kontrol edilmemiş bir mesaj üretirdi. Tek geçiş, adı `{{city}}` olan bir kullanıcının metne değişken sokmasını engeller. **Sınır:** Onaydan sonra geri çekilen izin, satır kuyruktaysa gönderimi durdurmaz (#17).

### 70. Claim, sonuç yazımı ve retry
- **Karar:** Claim tek bir autocommit ifadesidir: `FOR UPDATE SKIP LOCKED` ile seçer, `sending` yapar, yeni `claim_id` ve `locked_until` yazar; provider ondan sonra, kilitsiz çağrılır. Sonuç yalnız `claim_id` hâlâ aynıysa yazılır ve DB hatasında 5 saniye boyunca yeniden denenir. Deneme en fazla 5; `attempts` ve `next_attempt_at` satırdadır, bekleme 1 saniyeden ikiye katlanır (en çok 1 dakika, yarısına kadar rastgele kısalır). Reddedilen mesaj (408 ve 429 dışında 4xx) hemen `failed` olur. Süresi dolan `sending` satırları 5 saniyede bir ve açılışta kuyruğa döner; kapanışta yarıda kesilen çağrının satırı da böyle döner, deneme sayısı artmaz.
- **Alternatif:** Transaction'ı provider çağrısı boyunca açık tutmak; kapanışta kesilen satırı hemen geri bırakmak.
- **Neden:** Açık transaction bağlantıyı ve kilidi provider hızına bağlar. Kesilen çağrının sonucu bilinmez; lease beklemek aynı anahtarla tekrarın ilk çağrı bittikten sonra gitmesini sağlar. **Sınır:** Worker at-least-once'tır; lease içinde sonucu yazılamayan mesaj yeniden çağrılır, çift gönderimi provider'ın anahtar kontrolü engeller.

### 71. Kampanya bitişi tek UPDATE
- **Karar:** `campaign.FinishDelivered` bekleyen mesajı kalmayan tüm `sending` kampanyaları tek ifadeyle bitirir: en az bir `sent` varsa `completed`, yoksa `failed`. Her partiden sonra, 5 saniyede bir ve açılışta çalışır.
- **Alternatif:** Son mesajı yazan worker'ın kampanyayı bitirmesi; sayaç kolonu.
- **Neden:** "Son mesaj" iki worker ve iki kanal arasında yarışır; sonuç ile bitiş arasında ölen süreç kampanyayı sonsuza kadar `sending` bırakır. İfade idempotenttir, kaç kez çalıştığı önemli değildir. `Transition`'ın toplu halidir, yine `WHERE status = 'sending'` ile geçer.

### 72. Mock provider
- **Karar:** `cmd/mockprovider` ayrı binary, aynı imajda ve compose'ta ayrı servistir. `MOCK_PROVIDER_ERROR_RATE` (0.1) ve `MOCK_PROVIDER_LATENCY` (50ms) ile ayarlanır; hataların yarısı mesaj kabul edildikten sonra verilir. Aynı anahtar ikinci kez gelirse yeniden kabul edilmez; o çağrıda hata çıkmazsa ilk mesaj kimliği döner. Bilinen anahtarda da aynı oranla 503 dönebilir. `PROVIDER_URL` api için zorunludur.
- **Alternatif:** Mock'u api süreci içinde tutmak; hataları yalnız kabulden önce vermek.
- **Neden:** Kabulden sonraki hata, timeout'un en tehlikeli halidir: mesaj gitmiştir ama worker bilmez; anahtar ancak böyle sınanır. **Sınır:** Anahtarlar bellektedir, restart'ta unutulur. Kabul edilmiş bir mesajın bütün denemeleri 503 alırsa worker onu `failed` yazar; mesaj gitmiştir ama panelde başarısız görünür (#78). Mock 429 üretmez; 429 yolu `httptest` ile sınanır (#31).

### 73. Tailwind CSS ve shadcn-vue
- **Karar:** Bileşenler shadcn-vue ile (`reka-nova` stili, Reka UI üstünde) projeye kopyalanır, stil Tailwind CSS v4 ve marka token'larıyla (`docs/design-direction.md`) verilir. Sürümler sabittir. CLI'ın eklediği Google Fonts isteği, `tw-animate-css` ve gevşek sürüm aralıkları geri alındı.
- **Alternatif:** Aynı token'larla düz CSS ve elle yazılmış bileşenler; hazır görünümlü bir Vue bileşen kütüphanesi (Vuetify, PrimeVue).
- **Neden:** Kod bizde durur, test id'leri ve roller kendi DOM'umuzda kalır, klavye ve ekran okuyucu davranışı Reka UI'dan gelir. Hazır görünümlü kütüphane marka token'larıyla çakışırdı. **Sınır:** Kopyalanan dosyalar proje stilinde değildir (çift tırnak, noktalı virgül yok) ve `cn`, `reka-ui`, `class-variance-authority` bağımlılıkları gelir; her `add` sonrasında `style.css` ve `package.json` farkı elle kontrol edilir.

### 74. Uçtan uca test: ayrı `e2e/` paketi
- **Karar:** Playwright testi kendi `package.json`'ı olan `e2e/` altındadır ve yalnız `make e2e` ile koşar; production build'i nginx proxy'si üzerinden, mock modda gerçek backend'e karşı sürer. Her dosya önce `unknown_mock_scenario` yanıtını bekler; gerçek modda 404 gelir ve test durur.
- **Alternatif:** Playwright'ı `frontend/` bağımlılığı yapmak; testi `make verify`'a koymak.
- **Neden:** `frontend/` altında Vitest `*.spec.ts` dosyalarını da toplar ve web imajının `npm ci` adımı Playwright'ı indirir. `make verify` her görev sonunda koşar; tarayıcı ve bütün compose ister hale gelmemelidir. **Sınır:** CI'da koşmaz; mock modelin üretemediği hatalar (504 `timeout`, `llm_unavailable`, `recipient_overflow`, `audience_empty`) yalnız Go ve Vitest testlerindedir.

### 75. Olumsuzluk bekçisi: kaba bir anlam kontrolü
- **Karar:** Brief'te olumsuz bir ifade ("almayan", "yapmamış", "almadı", "değil", "hiç" gibi) varsa, ama kuralda `not_occurred` ya da `occurred_without_later` yoksa ve `unsupported_criteria` boşsa, cevap `proposal.rule` / `negation_missing` hatasıyla geçersizdir ve mevcut repair akışına girer; hata metni neyin eksik olduğunu söyler. Yalnız başka hata yokken çalışır. Tamirden sonra kural bütün diğer doğrulamalardan geçiyor ve yalnız bekçiye takılıyorsa kabul edilir; `unsupported_criteria`'ya "Brief'teki olumsuzluk kurala yansımamış olabilir." satırı eklenir ve onaylayan bunu kitle adımında görür. Sözleşme değişmez: `negation_missing` API'den dönmez, yalnız repair prompt'unda ve `llm_calls`'ta durur (uyarıyla geçen satır `passed`, hata listesi dolu). Gerçek bir doğrulama hatası yine 422'dir. Gerçek modelin 378 kişilik yanlış cevabı (`testdata/recorded-missing-negation.json`) test verisidir.
- **Alternatif:** Prompt'u yeniden değiştirmek; ikinci bir modele kuralı denetletmek; tamirden sonra da 422 vermek (ilk karar buydu).
- **Neden:** Validator biçimi görür, anlamı görmez; bu hata gerçek turda kitleyi genişletti. Prompt değişikliği denendi ve tutmadı. **Sınır:** Bu kaba bir kelime kontrolüdür, anlamı garanti etmez. Olumsuzluğun hangi koşula ait olduğunu bilmez: herhangi bir dışlama koşulu ya da tek bir desteklenmeyen kriter yeter, bu yüzden 286 yerine 234 bulan `not_occurred` kuralı geçer (#76). "-maz", "-madan" ve "yok" aranmaz. Yanlış alarm verebilir: "komedi", "Ankara'da olmayan" (`neq` yeter), içeriğe ait "hiç bu kadar ucuz olmamıştı". Yanlış alarmın bedeli bir fazla çağrı ve yersiz bir uyarı satırıdır; kaba bir kontrol kullanıcıyı engellememelidir, son sözü zaten insan söyler. Tamir çağrısının kendisi başarısız olursa (zaman aşımı, refusal, bozuk JSON) istek o hatayla biter, yani ilk cevaptaki geçerli kural kullanılmaz.

### 76. Kitle kuralında üst model: denendi, varsayılan değişmedi
- **Karar:** `LLM_SEGMENT_MODEL` varsayılanı `claude-haiku-5-5` kalır (#59). `claude-sonnet-5-5` birincil model olarak gerçek API'de aynı brief'le üç kez denendi (2026-12-03, `segment-v2`, bekçi açık, SDK retry 0, effort low, thinking alanı gönderilmeden): 1) 12 s'de 504 `timeout`, tamir 0, kitle yok; 2) 234 kişi (SMS 120, email 157), tamir 0; 3) 234 kişi (120, 157), tamir 0. Beklenen 286 (150, 179) üçte sıfır. Denemenin kodu geri alındı.
- **Alternatif:** Üst modeli varsayılan yapmak; süreyi ya da retry'ı artırıp yeniden denemek.
- **Neden:** Önceden konan ölçüt üçte üçtü. Ucuz model önceki üç denemede bir kez tuttu (234 `segment-v1` ile, 286 ve 378 `segment-v2` ile; brief'ler aynı değil), üst model hiç tutmadı. **Bilinen sınır:** İki model de "ekleyip satın almayan" ifadesini `purchase not_occurred 30` diye okuyabilir; bu #4'ün reddedilen alternatifidir, sepete eklemeden önce alışveriş yapmış 52 kişiyi dışarıda bırakır. Validator ve bekçi (#75) bunu yakalamaz; kuralı ve sayıyı onaydan önce insan kontrol eder. Timeout'un nedeni incelenmedi. Haiku'nun bekçiyle birlikte sonucu ölçülmedi.

### 77. Elle denemede bulunanlar: mock notu, adres, geçmiş
- **Karar:** Uygulama elle denendi, üç sorun çıktı. 1) Mock modda cevap anında ve hep aynı geliyordu, anahtarsız çalıştıran bunu bozuk sanırdı: `GET /api/mode` modu bildirir, arayüz ürün adının yanında açıklamalı "Örnek veri" chip'i ve ilerleme durumu gösterir, cevap `LLM_MOCK_DELAY` kadar bekler (compose'da 1s, smoke ve e2e'de 0), içerik üç varyant arasında döner; kural ve sayılar sabittir. 2) Yenilemede kampanya kayboluyordu: kimlik adres parametresinde durur, router eklenmedi. 3) Yeni kampanya eskisini kaybettiriyordu: `GET /api/campaigns/recent` en yeni 20 kampanyayı brief başı, durum ve gönderim sayılarıyla verir. Sol menü ilk beşini, `?view=campaigns` görünümü hepsini gösterir. Ayrıca üst bar kaldırıldı: logo, ad ve chip sol menünün en üstünde, tek "Yeni kampanya" tuşu en altında durur.
- **Alternatif:** Modu build sırasında arayüze gömmek; `vue-router` eklemek; listeyi tarayıcıda saklamak; yolu `GET /api/campaigns` yapmak.
- **Neden:** Modu yalnız backend bilir; tek sayfa için router fazladır; tarayıcıdaki liste başka makinede boştur ve durumu eskir. `GET /api/campaigns` mevcut bir testle 405'e sabittir, test gevşetilmedi. **Sınır:** Liste sayfalanmaz ve aranmaz; mod yanıtı alınamazsa chip görünmez.

### 78. İkinci model incelemesi: kalan bulgular
- **Karar:** Kod ikinci bir modele (Codex) incelettirildi. Yedi bulgu düzeltilmeden bırakıldı ve README "Bilinen sınırlar"a yazıldı: onay ekranda görülen kural sürümüne bağlı değil; sağlayıcı istemcisi yalnız 200'ü başarı sayıyor; mock sağlayıcı bilinen anahtarda hata dönebiliyor; her zaman doğru bir kural herkesi seçebiliyor; aynı telefon iki kullanıcı kaydında olabiliyor; gelecek tarihli olaylar pencereye giriyor; `Retry-After` altmış saniyede kesiliyor. Bulguların üç ayrıntısı: mock sağlayıcının kabul ettiği mesaj, denemelerin hepsi 503 alırsa panelde `failed` görünebiliyor (#72 buna göre düzeltildi); `architecture.md` 2xx'in hepsini başarı sayıyordu, kod yalnız 200'ü sayar (doküman koda göre düzeltildi); aynı partide birden fazla 429 gelirse son yazılan süre geçerli oluyor, kısa bekleme uzun olanı ezebiliyor.
- **Alternatif:** Yedisini teslimden önce düzeltmek; bulguları yazmadan geçmek.
- **Neden:** Onay sürümü, API sözleşmesini değiştirir ve tek kullanıcı varsayımında (#20) yalnız iki sekmede ortaya çıkar. 200 kontrolü sözleşmesi bizde olan mock provider'a göredir, gerçek provider'da sözleşmesine göre yazılır. Bilinen anahtarda hata, kaybolan cevabı sınar ve tekrar yine tek mesaj sayılır (#72). Her zaman doğru kuralı biçimden ayırmak anlam denetimi ister (#62); sayıyı insan görür. Aynı telefonda hangi kaydın izninin geçerli olduğu bir ürün kararıdır; tekillik kullanıcı başınadır (#14). Gelecek tarihli olayı seed üretmez, dış veri girişi yoktur. `Retry-After` üst sınırı, hatalı bir değerin kanalı saatlerce durdurmasını önler. **Sınır:** Gerçek provider ya da dış kullanıcı verisi bağlanırsa onay sürümü, 2xx, telefon, olay tarihi ve `Retry-After` yeniden ele alınmalıdır.
