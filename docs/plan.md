# Dilim planı

Her dilim ayrı bir oturumda yapılır, uçtan uca çalışır ve testiyle biter. Dilim sonunda `make verify` yeşil olmalı ve reviewer agent diff'i incelemiş olmalı.

Durum değerleri: `bekliyor`, `devam ediyor`, `tamam`.

| # | Dilim | Uçtan uca görünen | Test | Durum |
|---|---|---|---|---|
| D1 | İskelet, seed, CI | `docker compose up` ile migrate + deterministik seed (~5 bin kullanıcı), web açılır, `/healthz` ve `/readyz` çalışır. Makefile (`test`, `verify`), `.env.example`, GitHub Actions'ta `make verify` | readyz handler; seed sayıları; örnek brief'in kitlesi boş değil | tamam |
| D2 | Segment DSL | Elle verilen kural JSON'u API'den üç sayı döndürür | Validator table testleri, injection denemeleri, compile golden testleri, sonucun elle yazılmış SQL ile aynı olması | tamam |
| D3 | LLM ile segment | Brief'ten okunabilir kural, üç sayı ve desteklenmeyen kriterler | Mock senaryolar (geçerli, bozuk JSON, repair sonrası geçerli, repair de başarısız); Claude adaptörü httptest + kayıtlı yanıtlar (refusal, max_tokens dahil); `llm_calls` kaydı. Eval yapılmadı; yerine `make smoke` var (#29, #67) | devam ediyor (1a, 1b ve 2 tamam; frontend ekranı geldi, kalan: `slice-close`; eval yapılmadı, yerine `make smoke` var (#29, #67); plan `docs/d3-plan.md`) |
| D4 | İçerik üretimi ve kampanya okuma | `POST content` doğrulanmış SMS ve e-posta üretir, `GET campaign` kampanyayı sözleşmedeki biçimle döner; `make smoke` | Validator table testleri; tek repair; brief'in veri olarak gittiği güvenlik testi; mock senaryoları ile handler | devam ediyor (backend ve frontend ekranı geldi, kalan: `slice-close`) |
| D5 | Onay | Onay; limit aşımında red ve kişi sayısı | Çift onayda 409; aşımda red; izin filtresi; snapshot sayısının gösterilen sayıya eşit olması | devam ediyor (backend ve frontend ekranı geldi, kalan: `slice-close`) |
| D6 | Gönderim, mutlu yol | Onay → worker → mock provider (hep 200) → `sent` | Entegrasyon: provider'a gidenler snapshot'a eşit, tekrar yok | tamam |
| D7 | Gönderim hata yolları | Provider hata ve gecikme üretir (429 `httptest` ile, #72); retry, kanal duraklatma, lease recovery; hiç mesaj gitmezse kampanya `failed` | Fake clock ile kaydırmalı 1s pencerede en fazla 100 mesaj (retry dahil); 429 deneme sayısını tüketmez; timeout < lease; worker öldürülünce tekrar gönderim yok | tamam |
| D8 | Canlı dashboard | İki saniyede bir sorguyla canlı sayılar; `/metrics` | `delivery` sayıları; Prometheus formatı | bekliyor |
| D9 | Bağımsız review | Temiz bir oturum tüm repoyu brief, `DECISIONS.md` ve `CLAUDE.md`'ye göre inceler; bulgular düzeltilir | Bulgu listesi ve kapanışları | bekliyor |
| D10 | Teslim | README (kurulum, mimari özeti, yapılamayanlar: eval sonuç tablosu yapılmadı, yerine `make smoke` var), `make e2e`, `ai-sessions/` | e2e: compose up → brief → `completed`, tekrar gönderim yok | bekliyor |

**D1 notu:** D2'nin compile sonucunu karşılaştıracağı referans SQL `backend/internal/seed/seedtest` içindeki `SampleBriefAudienceSQL` (D2'de oraya taşındı); seed çıktısı `goldenFingerprint` ile sabit, (eval yapılmadı, seed'e bağlı eval fixture'ı yok); `ANTHROPIC_API_KEY` artık hiçbir container'a gitmiyor, D3'te `api`'ye açıkça eklenmeli; yerel shell'de `NODE_ENV=production` olduğundan npm komutları `--include=dev` ister. D2'ye geçilebilir: evet.

**D5 notu:** Base: 678069504017c6733b13a775c10f5963d505ea79. Oturum D5, D6 ve D7'yi birlikte kapsar (onay ve gönderim kuyruğu). Mutasyon (elle, geri kondu): claim'den `FOR UPDATE ... SKIP LOCKED` silinince `TestTwoWorkersSendEveryMessageOnce` ve `TestConcurrentClaimsNeverShareARow`, `UNIQUE` silinince `TestMessagesCannotRepeatARecipient` kırmızı; yalnız `SKIP LOCKED` silinip `FOR UPDATE` kalırsa testler yeşil kalır, çünkü satırlar yine kilitlidir (denendi). Onay bilinmeyen şehirli kuralı reddeder (#54, #68). Testleri kullanıcının isteğiyle ana oturum yazdı, #52'nin istisnası. `TestSchemaRejectsStatusesNoTransitionUsesYet` şema genişlediği için `TestSchemaAcceptsOnlyTheStatusesOfTheStateMachine` oldu. Yük altında bir kez kırmızı (reviewer, major): `TestTwoWorkersSendEveryMessageOnce` 10,22 saniyede, bir mesaj lease (10 s) dolunca ikinci kez çağrıldı. Koddan eleme: provider hep başarılı döndüğü için lease'i bekleten tek yol sonuç yazımının hata alıp vazgeçmesi; çift claim olsa ikinci çağrı lease'i beklemezdi. Yazım artık 5 saniye boyunca yeniden denenir ve aynı belirti hata enjekte edilerek teste bağlandı (`TestWorkerWritesAResultAgainAfterADatabaseError`). Yazımın aldığı asıl hata görülmedi (worker logu atılıyordu; artık test çıktısında) ve yeniden üretilemedi: CPU yükü altında `-race` ile 60 tekrar yeşil. DB 5 saniyeden uzun kesilirse ikinci çağrı mümkün, onu provider anahtarı keser (#70). #13'teki HTML template kurulmadı; email düz metin gider. Kullanıcı adındaki link kontrol edilmez. Mock provider anahtarları restart'ta unutur. Reviewer, minor, açık: `messages_claim` kısıtı `sending` olmayan satırda `claim_id` ve `locked_until`'den yalnız birinin dolu olmasını kabul eder; 100/s penceresi yalnız `pace` üzerinde ölçülür, gerçek çağrılarda retry ve 429 ile ölçen test yok; HTTP'den gelen 429'u worker'a kadar süren test yok (sınıflandırma ve worker ayrı test edilir) ve mock provider 429 üretmez (#72); #23 ve `architecture.md` adım 7 hâlâ `GROUP BY` der, kod `count(*) FILTER` kullanır; bilinmeyen şehir denetimi boş kitlede çalışmaz, sonuç `audience_empty` olur; kullanıcı alanlarındaki kontrol ve biçim karakterleri mesaja geçer (#63 yalnız şablonu denetler).

**D4 notu:** Base: bfd8db77d797067864252b530d806a3aefcd8bff. Sözleşme `docs/api-contract.md` (#66). Testleri kullanıcının isteğiyle ana oturum yazdı, test-writer ve mutasyon denemesi yok; bu dilim #52'nin istisnasıdır (reviewer, minor: #52'ye yazılmadı). `scripts/smoke.sh` `jq` yoksa bunu söylemez, "answer does not match the contract" der (reviewer, minor; açık). Modele kitle kuralı gönderilmez, yalnız brief gider. İçerik prompt'u bir kez sıkılaştırıldı (`content-v2`); gerçek API'de tek denemede tam tutmadı: şehir, "fark ettik" ve uydurma stok gitti, ama metinde "alışverişinizi tamamlamak" ve "tekrar aramızda görmek" kaldı (açık; validator bunu göremez, #62).

**Arayüz birleştirme notu:** Base: 53470673443719ac4d9a412f020be8e4670ff3e5. Oturum `frontend-flow` dalını `main`e alır ve gerçek backend ile uçtan uca çalıştırır; yeni özellik, yeniden tasarım ve refactor yok. Uçtan uca test `make e2e`'dir (DECISIONS #74). Gerçek Claude ile bir tur (2026-12-03, kampanya 45, `LLM_MAX_RETRIES=0`): 2 çağrı, 0 tamir, `completed` (SMS 206/206, email 228/228). Segment `claude-haiku-5-5`: 3593 giriş, 84 çıkış token, 2,0 s. İçerik `claude-haiku-5-5`: 1090 giriş, 317 çıkış token, 3,0 s. Toplam 4683 giriş, 401 çıkış. Görüntüler `docs/screenshots/`; 4, 5 ve 6 sayfa başlığının üstünden kırpıldı, çünkü tam sayfa çekimde yapışık başlık ortada kalıyordu.

Bilinen sorunlar (bu oturumda bulundu, düzeltilmedi):
- **Gerçek model kitleyi genişletti.** Brief "sepetine ürün ekleyip satın almayan" diyordu; model `occurred_without_later` yerine yalnız `add_to_cart occurred` yazdı ve `unsupported_criteria` boş kaldı. Kural geçerli olduğu için validator görmez. Kitle 378 kişi (SMS 206, email 228) oldu; satın almayanlarla sınırlı kural 286 kişi (150, 179) buluyor. Segment prompt'unda iki işleç arasında seçim bölümü var, yine de tutmadı. `docs/screenshots/` bu yanlış kitleyi gösterir; README'ye konmadan önce karar gerekir.
- nginx `api` adresini yalnız açılışta çözer. `api` yeniden yaratılıp IP'si değişirse `web` yeniden başlatılana kadar 502 döner; `make e2e` bu yüzden `web`'i yeniden başlatır, `make smoke` ve elle `docker compose up api` başlatmaz.
- `api` durmuşken proxy hemen hata vermez, bağlantı zaman aşımını bekler (10 saniyede yanıt gelmedi).
- `llm_calls` yazımı zaman aşımına uğrarsa yanıt 500 değil 504 olur (#61).
- İstemci isteği iptal ederse 504 eşlemesine düşer.
- Arayüzdeki `errors[].code` metinleri Go sabitleriyle otomatik karşılaştırılmaz; yeni kod genel metne düşer.
- Doğrulama hatası testinde (`errors` asla `null` değil) içerik için boş dizi durumu yok.
- `frontend` `npm audit` 5 moderate bulgu veriyor (yalnız geliştirme bağımlılıkları; `--omit=dev` ile 0).

Reviewer bir kez koştu: 0 blocker, 1 major. Major (`make e2e` düz `npm ci` koşuyordu; `NODE_ENV=production` olan shell'de Playwright kurulmazdı) düzeltildi. Açık minor'lar:
- 408'in ve 504 dışı statüyle gelen `timeout_error`'ın zaman aşımı sayılması için repoda resmî kaynak yok. docs-researcher bu oturumda 504 `timeout_error`'ı ve bunun 500 ile de gelebildiğini dokümanda buldu; 408 dokümanda yok, yalnız SDK retry ediyor.
- Bu eşleme ayrı bir karar olarak değil #66'nın içinde; alternatif ve nedeni yazılmadı.
- 504 ve 408 testleri `rate_limit_error` gövdeli fixture kullanır; farklı gövdeli 504 ayrıca denenmez.
- `failure.test.ts`'te 502 + `timeout` durumu çıkarıldı (sözleşme artık yalnız 504 diyor); arayüzün statüye değil koda baktığını gösteren tek test buydu.
- #74'ün nedeni eksik: `npm ci` yalnız npm paketini indirir, tarayıcıyı `playwright install` indirir.
- `playwright.config.ts` `WEB_PORT`'u `.env`'den okumaz; `.env`'de farklıysa shell'de de verilmelidir.
- Her `make e2e` geliştirme veritabanına yaklaşık 15 kampanya yazar; çakışma testinin gönderimi test bitince de sürer, config'teki "campaigns must not share the send rate" notu o test için doğru değil.
- Arayüzdeki `unknown_mock_scenario` metni gerçekte hiç görünmez; arayüz header'ı göndermez (#57).
- Reviewer'ın bir bulgusu kabul edilmedi: içerikteki "ücretsiz kargo" uydurma değil, brief'te yazıyor.

