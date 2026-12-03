# D3: brief'ten segment kuralı

Bu dosya D3'ün çalışma planıdır. Her oturum buradan devam eder; bilgi chat'te değil burada durur.

## Context

D2'de elle yazılan kural JSON'u `segment.Parse` → `segment.Count` ile üç sayı döndürüyor. D3, kuralı Claude'un brief'ten önermesini ekliyor. Claude yalnız DSL üretir. Backend kuralı `Parse` ve şehir whitelist'i ile doğrular. Kural geçersizse tek bir Sonnet repair yapılır. Geçerliyse sayım yapılır ve kampanya `audience_ready` olur.

Uygulama üç ayrı oturumda yapılır:

- **Parça 1a:** yalnız `segment` paketi: tek kaynaklı whitelist, şema ve prompt üretimi (1.1), şehir kontrolü ve şehir yükleyici (1.2) ve bunların testleri.
- **Parça 1b:** geri kalan her şey: `llm` interface ve mock, üretim servisi, migration, durum geçişi, HTTP, config, compose. Uçtan uca yalnız mock ile çalışır.
- **Parça 2:** önce şemanın gerçek API'de derlendiği görülür; sonra gerçek Claude adaptörü, repair, `llm_calls`.

Her parça kendi başına `make verify` yeşil biter ve tek commit ile kapanır. Push yok, AI attribution yok. Commit parçanın son adımıdır; sonraki parça temiz bir zeminden başlar.

**Reviewer her parçanın sonunda, commit'ten önce çalışır** ve yalnız o parçanın diff'ini görür (taban: bir önceki parçanın commit'i; 1a için `d79b992`). Bulgular kullanıcıya gösterilir, yalnız kabul edilenler düzeltilir, sonra commit.

Kapsam dışı:

- eval: yapılmadı, yerine smoke script gelecek (DECISIONS #29). Gerçek key ile yalnız Parça 2'deki çağrılar yapıldı.
- içerik (D4)
- frontend ekranı

## Ortak kurallar (tüm parçalar için)

- Her parçanın başında: CLAUDE.md, bu dosya, `docs/plan.md` D3 satırı, `docs/lessons.md`.
- **Testler önce, ayrı sub-agent yazar (#52).** Sub-agent: `.claude/agents/test-writer.md`.
  1. Ben önce yalnız tipleri ve imzaları yazarım; gövdeler `errors.New("not implemented")` (ya da sıfır değer) döner.
  2. Sub-agent'a yalnız şunlar verilir: bu imzalar, mevcut helper imzaları (`storetest.NewDB`, `segment.Parse/Count/Counts`, `seedtest.*`, `httpapi.NewRouter/Dependencies`) ve davranış listesi.
  3. Testler kırmızı başlar, ben yeşile çeviririm.
  4. Testi gevşetmem. Yanlış bulduğum bir test varsa kullanıcıya sorarım.
  5. Sınır (#52): sub-agent'ın dosya okumasını klasör bazında kısıtlayamıyoruz. Asıl garanti sıradır: testler yazılırken implementasyon henüz yok.
- Yeni `TestSecurityGate*` testi eklenince `backend/security-gates.min` güncellenir. Güncelleme yalnız Edit ile yapılır; ask onayı gelir.
- `DECISIONS.md` yalnız Edit ile değişir, üç satırlık formatta.
- Brief, raw_output ve API key hiçbir slog satırına yazılmaz. Log satırlarında yalnız şunlar olur: campaign_id, attempt, model, stop_reason, hata kodları, latency.
- Ara adımlarda yalnız hedefli `go test` paketleri çalışır. Tam `make verify` Stop hook'un işidir.

## Doğrulanmış API şekilleri (docs-researcher, 2026-12-01)

Kaynak linkleri docs-researcher çıktısında.

**SDK ve client**
- Modül `github.com/anthropics/anthropic-sdk-go/v2` v2.17.0. Go ≥1.25 gerekir; repo go 1.27.4 kullanıyor.
- `go get` ask kuralı altında; Parça 2'de onay istenir.
- Client seçenekleri:
  - `option.WithAPIKey`
  - `option.WithBaseURL` (test için)
  - `option.WithMaxRetries(int)`: varsayılan 2
  - `option.WithRequestTimeout(time.Duration)`: her deneme için ayrı
- SDK şunları retry eder: 408, 409, 429, 5xx, bağlantı hatası ve timeout. Context deadline retry'da yenilenmez.

**Modeller**
- `claude-haiku-5-5` ve `claude-sonnet-5-5`, config'ten okunur.

**Structured output (GA)**
- Go şekli: `OutputConfig: anthropic.OutputConfigParam{Format: anthropic.JSONOutputFormatParam{Schema: map[string]any{...}}, Effort: ...}`.
- JSON yanıtın text bloğunda gelir.
- Şemada olmayanlar:
  - recursive yapı
  - `minimum`, `maximum`, `maxItems`, `maxLength`
  - `oneOf`; aynı şema nesnesinde `anyOf` ile birlikte `type` ya da `properties`
- Şemada zorunlu: `additionalProperties: false`.
- Şemada olanlar: `enum`, `const`, `anyOf`, `$defs`, `$ref`.
- Enum'da harf büyüklüğü garanti edilmez.

**Karmaşıklık sınırları (docs-researcher, 2026-12-02)**

Kaynak: https://platform.claude.com/docs/en/build-with-claude/structured-outputs ("Schema complexity limits").

- Optional: "Total optional parameters across all strict tool schemas and JSON output schemas. Each parameter not listed in `required` counts toward this limit." Sınır 24.
- Union: "Total parameters that use `anyOf` or type arrays (for example, `"type": ["string", "null"]`) across all strict schemas." Sınır 16.
- Sınırlar istek başına, tüm strict şemaların toplamıdır.
- Belgelenmeyenler: bir `anyOf`'un dal sayısının sayılıp sayılmadığı, iç içe `anyOf`'un ayrı sayılıp sayılmadığı, `$ref` ile birden çok yerden kullanılan `$defs` girdisinin bir kez mi her kullanımda mı sayıldığı. `enum` ve `const` union olarak geçmiyor.
- Aşımda belgelenen hata yalnız iç sınırlar için: 400 "Schema is too complex for compilation." Derleme timeout'u 180 saniye. İç sınırların sayısal değeri belgelenmemiş.
- **Bizim sayım kuralımız (en kötü yorum):** her `$ref` yerinde açılır; `anyOf` ya da type array taşıyan her şema düğümü bir union sayılır (dallar sayılmaz, çünkü birim "parametre"); `required`'da olmayan her property her açılışta bir optional sayılır.

**stop_reason**
- Değerler: `end_turn`, `max_tokens`, `refusal`, `model_context_window_exceeded` ve diğerleri.
- `refusal` ve `max_tokens` çıktısı şemaya uymayabilir.

**Usage**
- `resp.Usage.{InputTokens, OutputTokens, CacheReadInputTokens}`, tipi int64.

**Thinking ve effort**
- Haiku 5.5: thinking `disabled`, effort high ve altında kabul edilir.
- Sonnet 5.5: thinking `disabled` 400 döner; maliyet effort low ile düşürülür.
- Thinking token'ları `max_tokens`'a sayılır.

**Hatalar**
- API hataları `errors.As(err, &*anthropic.Error)` ile yakalanır.
- Timeout için `errors.Is(err, context.DeadlineExceeded)`. Docs bunu teyit etmiyor; httptest ile kanıtlanacak.

**Parça 2 başında teyit edildi (docs-researcher ve modül kaynağı, 2026-12-03; v2.17.0)**
- `JSONOutputFormatParam{Schema}`; `anthropic.OutputConfigEffort("low")`; thinking kapalı: `ThinkingConfigParamUnion{OfDisabled: &ThinkingConfigDisabledParam{}}`.
- `WithAPIKey` `authorization: Bearer` gönderir. `WithRequestTimeout` deneme başınadır. Backoff 0,5s·2^n, en fazla 8s, en çok %25 eksiltilir. `Retry-After` backoff'un yerine geçer, üst sınırı yoktur; bekleme caller context'i ile kesilir.
- Caller context'i bitince dönen hata onun `Err()`'idir; son denemenin timeout'u `context.DeadlineExceeded`'dir (testle kanıtlı).
- `(*anthropic.Error).Error()` URL ve ham gövde taşır; loglanmaz.

---

## Parça 1a: segment paketi (whitelist, şema, prompt, şehirler) — bitti (2026-12-02)

### 1.1 Tek kaynak: whitelist'ten schema ve prompt (`internal/segment/vocabulary.go`)

- `rule.go`'daki map'ler ve `limits.go` sabitleri tek kaynak kalır. Operatörün `value` mı `values` mı, `later_event` isteyip istemediği `rule.go`'daki tek bir yerde durur; `Parse` ve şema ikisi de onu kullanır.
- `segment.Vocabulary()` sıralı listeleri döner: group key'ler, attribute'lar, event'ler, operatörler (tek değerli, çok değerli, zaman pencereli, `later_event`'li) ve limitler.
- `segment.OutputSchema(cities []string) (map[string]any, error)` şemayı kurar. Şehir listesi boşsa, bir şehir `Parse`'ın değer kurallarına uymuyorsa ya da bir şehir listede iki kez geçiyorsa hata döner.
  - Recursion kullanmaz. Grup derinliği `MaxGroupDepth`'e kadar `$defs` ile açılır. Son seviye yalnız koşul içerir.
  - Grup ile koşul aynı `anyOf` içinde düzleştirilir; ayrı bir "grup ya all ya any" union'ı yoktur.
  - Her koşul varyantı ayrı bir `$def`'tir. Tüm alanları `required`'dır, yani optional sayısı 0.
  - Koşul varyantları:
    - `cityValue`: `attribute` const `city`, `op` enum `eq|neq`, `value` enum şehirler
    - `cityValues`: `attribute` const `city`, `op` enum `in|not_in`, `values` şehir enum'undan oluşan array
    - `eventWindow`: `event` enum, `op` enum `occurred|not_occurred`, `within_days` integer
    - `eventWithLater`: `event` enum, `op` enum `occurred_without_later`, `later_event` enum, `within_days` integer
  - Zarf: `{outcome: enum rule|too_vague|everyone, rule: anyOf[all-grup, any-grup, null], unsupported_criteria: string[]}`, hepsi required.
  - **Sayım (en kötü yorum):** union 15/16 (zarftaki `rule` 1 + 2. seviye 2 + 3. seviye 4 + koşul 8), optional 0/24. Tanım başına sayılırsa union 4. Sınıra 1 kaldı: yeni bir grup seviyesi ya da yeni bir `anyOf` parametresi sınırı aşar. Yeni koşul varyantı union sayısını değiştirmez (dal sayılmaz).
- `segment.PromptRules(cities []string) string`: system prompt'un kural bölümü. Şemanın ifade edemediği limitleri (gün 1..365, en fazla 10 koşul, en fazla 20 değer, 64 rune) sabitlerden yazar. Bu limitleri yalnız `Parse` uygular.
- **Drift testi** (`vocabulary_test.go`) şunları kontrol eder:
  - Şemadaki her enum kümesi ilgili map'in key'lerine birebir eşit.
  - Şemadan üretilen her koşul varyantı örneği `Parse`'tan geçer.
  - Her operatör en az bir varyantta geçer.
  - `MaxGroupDepth+1` seviyesi şemada yok.
  - Prompt metni limit sabitlerini içerir.
  - Union ve optional sayısı yukarıdaki kuralla sayılır; 16 ya da 24 aşılırsa kırmızı.

### 1.2 Şehir kontrolü

- Yeni hata kodu `CodeUnknownCity` ve yeni metot `segment.(Rule).UnknownCities(allowed []string) []Error`.
- `Parse` imzası değişmez. `/api/segments/count` davranışı da aynı kalır: count şehir kontrolü yapmaz, bilinmeyen şehir 200 ve 0 kişi döner (testle sabit). Claude yolunda bilinmeyen şehir hatadır; fark ve nedeni #54'te.
- Şehirler `SELECT DISTINCT city COLLATE "C" AS city FROM users ORDER BY city` ile okunur. `COLLATE "C"` byte sırasına göre sıralar; DB locale'inden bağımsızdır, İ sorunu çıkmaz.
- Yükleyici `segment.LoadCities(ctx, pool) ([]string, error)` (plan `segmentgen.LoadCities` diyordu; `segmentgen` 1b'de geldiği ve sıralama testi buna bağlı olduğu için 1a'da `segment` paketine kondu). Read-only tx ve statement timeout ile çalışır. Kullanıcı yoksa hata döner.
- Prompt ve şema enum'u şehirleri aynı sırada kullanır.

### 1a testleri (test-writer, önce)

- drift testi ve union/optional sayımı
- `UnknownCities` table testi
- `COLLATE "C"` sıralamasının deterministik olduğu
- şehir enum'unun sırası DB sırasına eşit

### 1a kararları

- #52: testleri önce ayrı sub-agent yazar; sınırı
- #53: şema whitelist'ten açılarak üretilir; recursive yok; karmaşıklık sayımı
- #54: şehir whitelist'i `UnknownCities` ve `COLLATE "C"` ile

### 1b için notlar (1a'dan)

- Şehir yükleyici `segment.LoadCities`; `segmentgen` bunu çağırır, kendi yükleyicisini yazmaz.
- `OutputSchema` hata döner (boş şehir listesi, geçersiz şehir değeri ya da tekrar eden şehir); `Generate` bunu 500 olarak ele alır. `LoadCities` `DISTINCT` kullandığı için tekrar normalde gelmez.
- Union sınırına 1 kaldı. 1b'de şemaya `anyOf` eklenmez; mock senaryosu seçimi şemaya değil isteğe bağlıdır.
- `UnknownCities` yolları `Parse` hatalarıyla aynı biçimde (`$.all[0].values[1]`); repair prompt'u ikisini aynı listede verebilir.
- Zarfın `outcome` değerleri `vocabulary.go`'da unexported `outcomes` listesinde (`rule`, `too_vague`, `everyone`). `segmentgen` bunlara ihtiyaç duyarsa export edilir; ikinci bir liste yazılmaz.
- `PromptRules` yalnız kural bölümüdür: zarf, `outcome` anlamları, gruplar, koşullar, limitler ve en sonda şehirler. Brief'i ve görev metnini `segmentgen`'in system prompt'u ekler; şehirler son satırda kalır (test şehir sırasını ilk geçişe göre ölçer).
- Prompt rıza alanlarının adını hiç geçirmez (`TestSecurityGateSchemaAndPromptOfferNoConsentFields`); `segmentgen`'in eklediği metin de geçirmemeli, 1b testi bunu tüm system prompt için tekrarlamalı.
- `test-writer` agent'ı artık oturumda listeleniyor; 1b'de doğrudan `subagent_type: test-writer` ile çağrılır. Bash'i yok: `go vet` ve testleri ana oturum çalıştırır, sonucu ona iletir; kırmızı başlangıcın derleme hatası değil assertion hatası olduğuna bakar (#52).
- `TestOutputSchemaComplexityStaysWithinDocumentedLimits` union 15 ve optional 0'ı birebir bekler; şema değişirse bu sayılar bilinçli güncellenir.
- Güvenlik gate testi `security_vocabulary_test.go`'da; `ask` kuralı altında.

### D5 için not

- Elle düzenlenen kural da onaydan önce `UnknownCities` kontrolünden geçmeli. Count yolu bilinmeyen şehri 0 kişi sayar (#54); onay yolu bunu sessizce 0 alıcılı kampanyaya çevirmemeli.

### 1a mutasyon denemeleri

Kod bilerek bozuldu, test kırmızı oldu, kod geri alındı:

- `citiesSQL`'de `ORDER BY city DESC` → `TestLoadCitiesReturnsDistinctCitiesInByteOrder` ve `TestLoadCitiesSeededOrderIsStableAndFeedsSchemaAndPrompt`.
- Şemada grup derinliği `MaxGroupDepth+1` → `TestOutputSchemaNestingReachesExactlyMaxGroupDepth` ve `TestOutputSchemaComplexityStaysWithinDocumentedLimits`.
- `UnknownCities` hata yolu (path) bozuldu → `TestUnknownCitiesReportsEveryUnknownValueInDocumentOrder`.
- `takesSingleValue` operatör ayrımı değiştirildi → `parse_test.go`, `compile_test.go` ve security testleri.

Reviewer sonrası eklenen testler mevcut koda karşı ilk denemede yeşildi; her biri bir mutasyonla denendi:

- Prompt'ta `MaxGroupDepth+1` → `TestPromptRulesStatesLimitsVocabularyAndCities`.
- Şehir satırı limitlerin önüne alındı → `TestPromptRulesEndsWithQuotedCityList`.
- `OutputSchema` şehir değer kontrolünü atladı → `TestOutputSchemaRejectsCitiesThatParseRejects`, `TestOutputSchemaCityValidation`.
- `citiesSQL`'den `COLLATE "C"` silindi → `TestLoadCitiesUsesByteOrderWhenColumnCollationIsNot` kırmızı; eski `TestLoadCitiesReturnsDistinctCitiesInByteOrder` yeşil kaldı (reviewer haklıydı).
- `LoadCities` `readOnly` yerine doğrudan `pool` ile sorguladı → `TestLoadCitiesRunsInReadOnlyTransactionWithTimeout`.
- Count handler'ı 0 eşleşmede 422 döndü → `TestSegmentCountUnknownCityMatchesNobody`.
- `compile.go`'da `in` için `= ANY(` yerine `= ALL(`; ayrı denemede `in` yalnız ilk değeri bağladı (`values[:1]`) → ikisinde de `TestSegmentCountUnknownCityBesideSeededCityChangesNothing` kırmızı (`Matched` 1795 yerine 0); `TestSegmentCountUnknownCityMatchesNobody` iki mutasyonda da yeşil kaldı.

---

## Parça 1b: llm, mock, üretim, migration, HTTP — bitti (2026-12-03)

Base: 6569e2c3377641ed017c595df7e6cfe903c35486

### 1.3 `internal/llm` interface ve mock

- `llm.Client` interface'i: `Complete(ctx, Request) (Response, error)`.
  - `Request{Model, System, User string; Schema map[string]any; MaxTokens int64; Effort string; DisableThinking bool}`
  - `Response{Text, StopReason, Model string; InputTokens, OutputTokens, CacheReadInputTokens int64}`
  - Sentinel hatalar: `ErrTimeout`, `ErrUnavailable`.
- `llm/mock` iki şekilde kullanılır:
  - Testlerde `mock.Scripted(responses...)`. Gelen `Request`'leri kaydeder.
  - Runtime'da `mock.New(scenario)`. Senaryolar:
    - `valid` (varsayılan, örnek brief kuralı)
    - `malformed`
    - `unknown_field`
    - `unknown_city`
    - `limit_overflow`
    - `refusal`
    - `max_tokens`
    - `too_vague`
- **Senaryo seçimi:** varsayılan `LLM_MOCK_SCENARIO` env'inden gelir. İstek başına da seçilebilir (ör. `X-LLM-Mock-Scenario` header'ı), ama **yalnız `LLM_MODE=mock` iken**. Handler header'ı yalnız mock modda context'e koyar; bilinmeyen senaryo adı 400. Claude modda header yok sayılır.
  - Güvenlik testi (`TestSecurityGate*`): router claude modunda (kaydeden sahte client ile) kurulur, header gönderilir; client'a giden istekte ve context'te senaryo yoktur, yanıt header'dan etkilenmez.
- Mock çıktısı da gerçek çıktıyla aynı yoldan geçer: zarf, `Parse`, `UnknownCities`.

### 1.4 Üretim servisi, repair yok (`internal/segmentgen`)

`Generate(ctx, campaignID, brief) (Result, error)` şu adımları izler:

1. Şehirleri `segment.LoadCities` ile yükler. System prompt'u ve şemayı üretir. `PromptVersion = "segment-v1"`.
2. Segment modeline tek çağrı yapar.
3. Önce `stop_reason`'a bakar:
   - `refusal` → `ErrRefusal`
   - `max_tokens` ya da `model_context_window_exceeded` → `ErrMaxTokens`
4. Zarfı `DisallowUnknownFields` ile parse eder.
5. `outcome` alanına göre:
   - `too_vague` ya da `everyone` → `ErrNeedsCriteria{Reason}`
   - `rule` → `segment.Parse` ve ardından `UnknownCities`
   - `outcome=rule` olup rule boşsa, ya da rule dolu olup outcome başka bir değerse: validation hatası.
6. Hata varsa `ErrInvalid{Errors}` döner. Repair Parça 2'de bu noktaya eklenir.

Prompt kuralları:
- Brief yalnız user mesajında, `<brief>` etiketinin içinde durur.
- System prompt brief'ten bağımsızdır: sabit metin, vocabulary ve şehirler.

### 1.5 Migration, durum geçişi, HTTP

**Migration `00002_campaigns.sql`**
- `campaigns` tablosunda **yalnız bu parçada gerçekten yazılan kolonlar** olur: id, brief, status, rule, unsupported_criteria, üç sayı, zaman damgaları. İçerik, onay ve gönderim kolonları yok; sonraki dilimler kendi migration'ı ile ekler.
- Status CHECK yalnız `draft` ve `audience_ready`. Sonraki dilimler kendi migration'ı ile genişletir.
- Boş brief için CHECK.
- `llm_calls` bu parçada yok.

**Durum geçişi (`internal/campaign/transition.go`)**
- `Transition(ctx, tx, id, from, to)`: `UPDATE ... WHERE id=$1 AND status=$from`. Etkilenen satır 0 ise `ErrConflict`.
- **Segment üretme `draft` ve `audience_ready` durumunda tekrar çağrılabilir.** Kullanıcı brief'ini düzeltip yeniden dener. Tx içinde mevcut durum `FOR UPDATE` ile okunur; izinliyse `Transition(from=mevcut, to=audience_ready)` (`audience_ready → audience_ready` geçerli bir geçiştir; kural ve sayılar üzerine yazılır).
- Başarılı akış tek tx'te çalışır:
  - kuralı yazar (Parse'tan geçmiş ham `rule` byte'ları)
  - `unsupported_criteria`'yı ve üç sayıyı yazar
  - durumu `audience_ready` yapar
- LLM hatası durumu ve önceki kuralı değiştirmez.

**`POST /api/campaigns {brief}`**
- `MaxBytesReader` 8 KiB. Brief 1..2000 rune olmalı.
- Boş ya da yalnız boşluk → 422. Başarılı → 201 `{id, status}`.

**`POST /api/campaigns/{id}/segment`** (handler context timeout 60s)

| Kod | Gövde / durum |
|---|---|
| 200 | `{campaign_id, status, rule, unsupported_criteria, matched, sms_eligible, email_eligible}` |
| 400 | mock modda bilinmeyen senaryo adı |
| 404 | kampanya yok |
| 409 | durum `draft` ya da `audience_ready` değil (yani onaydan sonra) |
| 422 | `{error:"segment_invalid", errors:[...]}` |
| 422 | `{error:"brief_needs_criteria", reason:"too_vague"\|"everyone", unsupported_criteria}`. Durum değişmez; DSL'e "tüm kullanıcılar" kuralı eklenmez. |
| 502 | `{error:"llm_refusal"\|"llm_max_tokens"\|"llm_unavailable"}` |
| 504 | timeout |
| 500 | diğer hatalar |

- 409 yolu: 1b'de CHECK yalnız iki durum içerdiği için DB'de onaylı kampanya kurulamaz. İzinli durum listesi tek bir fonksiyonda durur ve table testiyle kanıtlanır; uçtan uca 409 testi D5'te approve ile gelir.

**Router ve wiring**
- Router `Dependencies`'e `Segmenter` eklenir; nil ise panic.
- `main.go` wiring yapılır ve bir cmd testi gerçek handler ile segment endpoint'ine 200 bekler (D2 dersi).

**Config**
- `LLM_MODE` (bu parçada yalnız `mock` desteklenir; `claude` → başlangıç hatası "Parça 2")
- `LLM_MOCK_SCENARIO`
- `LLM_SEGMENT_MODEL`
- `LLM_MAX_TOKENS`

**Compose ve env**
- Yalnız `api` servisine `LLM_MODE` ve `LLM_MOCK_SCENARIO` eklenir. `ANTHROPIC_API_KEY` henüz hiçbir yere eklenmez.
- `.env.example` güncellenir.

### 1.6 Parça 1b testleri (test-writer, önce)

**segmentgen** (mock ile)
- geçerli kural
- bozuk JSON
- whitelist dışı alan
- olmayan şehir
- limit aşımı
- `too_vague` ve `everyone` (çağrı sayısı 1)
- refusal ve max_tokens
- hata durumunda durum ve önceki kural değişmez

**campaign**
- izinli durum listesi table testi (`draft`, `audience_ready` izinli; diğer her değer 409)
- `audience_ready` kampanyada yeniden üretim kuralı ve sayıları değiştirir

**httpapi**
- create: 201, 422, 413
- segment 200: sayılar `seedtest.SampleBriefAudienceSQL` ile birebir aynı
- ikinci çağrı 200 (`audience_ready`'den yeniden üretim)
- 404, her iki 422, 502, bilinmeyen senaryo 400
- istek başına senaryo mock modda uygulanır

**Security gate'ler** (`TestSecurityGate*`)
- System prompt farklı brief'lerde byte olarak aynı. Brief system'de yok, yalnız user mesajında.
- Injection brief'leri: talimat, SQL, `email_opt_in` alanı, sahte `</brief>` etiketi. Mock bu talimatlara "uyan" çıktılar döner. Beklenen sonuç: hepsi reddedilir, DB'ye kural yazılmaz, durum değişmez.
- Log yakalama: brief ve raw output hiçbir log satırında yok.
- Claude modda senaryo header'ı yok sayılır.

### 1.7 Parça 1b dokümanları ve kararları

**`DECISIONS.md`**
- #55: belirsiz ve "herkese" brief'i 422 `brief_needs_criteria` alır; all-users kuralı yok
- yeniden üretim (`draft` ve `audience_ready`), migration'da yalnız yazılan kolonlar ve istek başına mock senaryosu için gerekiyorsa ayrı kararlar

**Diğer dokümanlar**
- `docs/architecture.md`: iki endpoint ve yanıt kodları.
- `docs/plan.md`: D3 satırına "1b tamam" notu.
- `docs/lessons.md`: oturumda çıkan dersler, her biri `Önlem:` ile.

### 1.8 Parça 1b doğrulaması

1. Hedefli `go test`.
2. Stop hook `make verify` yeşil (guards: route'lar architecture.md'de).
3. `make up` ile mock modda: create → segment → 200 ve üç sayı. Header ile `malformed` → 422.
4. Reviewer yalnız 1b diff'i ile (taban: 1a commit'i), bulgular kullanıcıya, kabul edilenler düzeltilir.
5. Tek commit.

### 1b mutasyon denemeleri

Koda karşı ilk denemede yeşil olan testler ve kritik kurallar için kod bilerek bozuldu, test kırmızı oldu, kod geri alındı:

- `00002_campaigns.sql` status CHECK'i her değeri kabul etti → `TestSchemaRejectsStatusesOutsideDraftAndAudienceReady`.
- `/api/campaigns` ve `/api/campaigns/{id}/segment` her method'u kabul etti (iki ayrı deneme) → `TestCampaignRoutesOnlyAcceptPost`.
- `CanGenerateSegment` default'u `true` → `TestCanGenerateSegmentAllowsOnlyDraftAndAudienceReady`.
- Brief'te ve kriterde U+FFFD kontrolü silindi (iki ayrı deneme) → `TestCreateCampaignRejectsBadBriefs`, `TestGenerateRejectsBrokenEnvelopes`.
- `keyPath` anahtarı kısaltmadı → `TestGenerateShortensAndQuotesAnUnusualUnknownKey`. Anahtar tırnaklanmadığında test ilk denemede yeşil kaldı; test sıkılaştırıldı, aynı mutasyon artık kırmızı.
- `SaveSegment` veriyi transaction dışında, kilitsiz yazdı → `TestSaveSegmentKeepsNothingWhenTheWriteFailsInTheMiddle`. Kilit dururken transaction dışı yazma kendi kendini kilitler ve test timeout ile düşer.
- `SaveSegment` ikinci `Parse` kontrolünü atladı → `TestSaveSegmentRejectsRulesThatParseRejectsAndChangesNothing`.
- `Transition` `from` koşulunu yok saydı → `TestTransitionMovesTheCampaignOnlyFromTheExpectedStatus`.
- Şehir kontrolü atlandı → `TestSecurityGateObeyedInjectionsAreRejected`, `TestGenerateReportsUnknownCities`.
- `refusal` stop reason'ı yok sayıldı → `TestGenerateChecksStopReasonBeforeText`.
- Claude modda senaryo header'ı okundu → `TestSecurityGateClaudeModeIgnoresTheMockScenarioHeader`.
- İstemci hatasının metni hataya eklendi → `TestGenerateWrapsOtherClientErrorsWithoutTheirText`.
- Log satırında kod yerine hata cümlesi, fazladan alan, hep INFO, farklı timeout kodu (dört ayrı deneme, kopyada) → `TestGenerateLogsOnlyCodes`.
- Kriterde kontrol karakteri kontrolü silindi → `TestGenerateRejectsFormatAndLineBreakCharactersInCriteria` (U+0085), `TestGenerateRejectsBrokenEnvelopes`.

### 1b reviewer notları (düzeltilmedi, minor)

Reviewer bir kez koştu: 0 blocker, 1 major. Major (kriterlerde görünmez Cf karakterleri kabul ediliyordu) düzeltildi. Açık minor'lar:

- `httpapi/campaigns.go` `briefProblem` Cf karakterlerini (zero-width, tag) geçirir; yalnız U+200B'den oluşan brief `brief_empty` almaz. `brief_invalid` ve 2000 rune sınırının `DECISIONS.md` kaydı yok.
- `segmentgen.go` `errorCodes` default dalı `context.Canceled`'ı da `timeout` diye loglar; sonradan eklenen hata tipi de sessizce `timeout` olur. Canceled için test yok.
- `transition_test.go:97` ve `campaign_test.go:299` yalnız `updated_at`'in geri gitmediğine bakar; `updated_at = now()` silinse yeşil kalır.
- Tüm system prompt'ta rıza alanı adı olmadığını kontrol eden test (`TestGenerateBuildsSystemAndUserMessages`) security gate değil; `ask` kuralı ve gate sayısı onu korumaz.
- `envelope.go` bilinmeyen ya da tekrar eden anahtar hatalarının sayısı sınırsız; `max_tokens` kadar anahtar 422 gövdesini ve Parça 2'de repair prompt'unu şişirir. Sınır Parça 2'den önce kararlaştırılır.

### Parça 2 için notlar (1b'den)

- Repair `segmentgen.Generate` içinde, `evaluate` `*ErrInvalid` döndüğü yere eklenir; `logAttempt`'teki `attempt` değeri 1 sabittir, denemeye göre verilmeli.
- `newAPIHandler` yalnız mock client kurar; `LLM_MODE=claude` şu an `loadLLMConfig`'te başlangıç hatasıdır.
- `clientError` bilinen hata türünü korur, metni düşürür; adaptör yalnız `llm.ErrTimeout` ve `llm.ErrUnavailable` sarar.
- `docker-compose.yml`'da `ANTHROPIC_API_KEY` api'ye hâlâ verilmiyor; Parça 2'de yalnız api'ye eklenir.
- Brief model'e olduğu gibi gider, sahte `</brief>` kaçırılmaz; yaptırım validator'dadır.
- Brief düzenleme ve kampanya okuma (GET) endpoint'i yok; düzeltilen brief yeni kampanya demektir.

---

## Parça 2: gerçek Claude, repair, `llm_calls` — bitti (2026-12-03)

Base: 8b5911276adff16fc9ea87140b87604d2b62acf9

### 2.0 İlk iş: şema gerçek API'de derleniyor mu

- Adaptörden önce, `segment.OutputSchema(seed şehirleri)` gerçek API'ye **bir kez** gönderilir. Gerçek key ile, elle, `make test` dışında; çağrıdan önce kullanıcı onayı alınır.
- Kısa bir brief ve küçük `max_tokens` yeterli; amaç şemanın kabul edilmesi.
- 400 (ör. "Schema is too complex for compilation." ya da desteklenmeyen özellik) gelirse adaptöre geçilmez. Seçenekler kullanıcıya gösterilir (ör. şemada derinlik 2, `Parse` 3 kalır) ve şema 1a'daki drift testiyle birlikte düzeltilir.
- Sonuç (kabul ya da hata metni) bu dosyaya yazılır.

**Sonuç (2026-12-03): kabul edildi.** 10 seed şehri, 3059 byte şema, `claude-haiku-5-5`, `stop_reason=end_turn`, 3062 input / 59 output token, 2613 ms. Çıktı: `{"outcome":"rule","rule":{"all":[{"attribute":"city","op":"eq","value":"İstanbul"}]},"unsupported_criteria":[]}`. Key okunmadı; çağrı compose üzerinden `api` ortamında yapıldı.

### 2.1 Hazırlık

- docs-researcher'a "Teyit edilmedi" maddeleri sorulur. Ayrıca SDK sürümünde değişiklik olup olmadığına bakılır.
- `go get github.com/anthropics/anthropic-sdk-go/v2@v2.17.0` (ask onayı).

### 2.2 `llm/claude` adaptörü

- Kullandığı seçenekler: `WithAPIKey`, `WithRequestTimeout(LLM_TIMEOUT)`, `WithMaxRetries(LLM_MAX_RETRIES)`, test için `WithBaseURL`.
- Kendi retry döngüsü yoktur.
- `WithoutEnvironmentDefaults`: SDK ortamdan hiçbir şey okumaz.
- Text bloğunu seçer, thinking bloklarını atlar.
- Hata eşlemesi:
  - `*anthropic.Error` → `ErrUnavailable` (status yalnız log'da)
  - deadline → `ErrTimeout`
- Model ayarları:
  - Haiku: thinking disabled, effort low.
  - Sonnet: effort low; thinking varsayılan kalır (disabled 400 verir).
- Fallback açılmaz; refusal hata olarak döner.
- Config:
  - `LLM_MODE=claude` desteklenir; key boşsa başlangıç hatası, mock'a düşülmez. `LLM_MODE` boşsa mock.
  - Yeni değişkenler: `LLM_REPAIR_MODEL` (varsayılan `claude-sonnet-5-5`), `LLM_TIMEOUT` (varsayılan 12s; planda 20s idi), `LLM_MAX_RETRIES` (varsayılan 1; planda 2 idi). Neden: 20s ve 2 retry tek çağrıda 61,5s eder, 60s handler'a sığmaz (DECISIONS #58).
- Compose: `ANTHROPIC_API_KEY: ${ANTHROPIC_API_KEY:-}` ve yeni model env'leri yalnız `api` servisine. `check-guards.sh` yeşil kalmalı.

### 2.3 Repair

- `segmentgen` 1.4'teki 6. adıma tek bir repair çağrısı ekler. Repair repair modeline gider.
- User mesajı: brief, önceki çıktı ve hata listesi (`path, code, message`).
- Repair çağrısında da önce `stop_reason`'a bakılır.
- Repair de başarısız olursa `ErrInvalid{Errors}` (son çıktının hataları) → 422 `segment_invalid`. Ayrı hata tipi yok; kod aynı.
- `refusal`, `max_tokens` ve `brief_needs_criteria` repair'a girmez.

### 2.4 `llm_calls` (migration `00003_llm_calls.sql`)

- Kolonlar: architecture.md'dekiler, ek olarak `passed boolean`, `error_kind text`. Cache token kolonu yok (kullanıcı kararı).
- FK `campaign_id`, index `(campaign_id, created_at)`.
- Her deneme bir satır yazar, transport hatası da dahil (o durumda `stop_reason` boş, `error_kind` dolu). Satırlar kind `segment` ve attempt 1/2 taşır.
- `raw_output` DB'de tutulur, log'a yazılmaz.

### 2.5 Parça 2 testleri (ana oturum yazdı; kullanıcı kararı: test-writer ve mutasyon yok)

**`llm/claude`** (httptest)
- Fixture'lar `testdata/handwritten-*.json`; her dosyada `"_fixture": "handwritten"` alanı var.
- Fixture durumları:
  - geçerli
  - bozuk JSON
  - whitelist dışı alan
  - olmayan şehir
  - limit aşımı
  - refusal
  - max_tokens
- İstek gövdesi kontrolü:
  - model config'ten geliyor
  - `output_config.format` ve `max_tokens` var
  - thinking/effort ayarları doğru
  - brief yalnız user mesajında
- 429 → 200 akışı: SDK'nın retry yaptığı kanıtlanır.
- Yavaş httptest server ile timeout → `ErrTimeout`. Fixture değil, gerçek gecikme.

**segmentgen**
- bozuk → repair → geçerli
- repair de başarısız
- refusal ve max_tokens'ta çağrı sayısı 1
- `llm_calls` satırları ve tüm alanları

**httpapi**
- 504 timeout
- repair sonrası 422

**Security gate'ler**
- Adaptörün gönderdiği system alanı farklı brief'lerde byte olarak aynı.
- API key ve brief adaptör loglarında yok.
- Claude modda mock senaryo header'ı yok sayılır (1b'deki test gerçek adaptör wiring'i ile de geçer).

### Uygulama notları (Parça 2)

- `max_tokens` 4096 12 saniyede bitmeyebilir; o zaman sonuç `llm_max_tokens` değil `timeout`.
- `LLM_SEGMENT_MODEL`'e Sonnet verilirse istek 400 alır (thinking disabled) → `llm_unavailable`.
- Çalışan mock repair'de aynı senaryoyu tekrarlar; repair'in başarılı yolu yalnız `mock.Scripted` ile testte görülür.

### Reviewer (2026-12-03): blocker ve major yok; küçükler açık

- `claude/testdata` elle yazılmış yanıtlardır, kayıt değildir; #28, CLAUDE.md invariant 7 ve plan.md "kayıtlı yanıtlar" der. refusal, `max_tokens` ve thinking gövdeleri gerçek API ile karşılaştırılmadı.
- `llm_calls` insert'i kendi 2s süresinde dolarsa hata `context.DeadlineExceeded` sarar ve yanıt 500 değil 504 olur (#61 500 der). Yavaş insert testi yok.
- İstemci kopması (`context.Canceled`) `error_kind`'a `timeout` yazılır; gerçek timeout'tan ayrılmaz.
- `TestSecurityGateDefaultBudgetFitsTheHandler` `httpapi`'deki süreyi değil, `budget_test.go`'daki `handlerLimit` sabitini kullanır; handler süresi düşerse yalnız `TestSegmentRequestFitsTheHandlerLimit` yakalar.
- `docs/plan.md` D3 satırı parça kapanmadan güncellenmişti; kapanışla birlikte geçerli oldu.

### Örnek brief, gerçek API (2026-12-03, tek çağrı, SDK retry 0)

Brief: "İstanbul'da son 30 günde sepete ürün ekleyip alışveriş yapmayan kullanıcılara kampanya gönder."

- `claude-haiku-5-5`, `end_turn`, 1948 ms, 3209 input / 108 output token. Doğrulamadan ilk çağrıda geçti; repair çalışmadı. HTTP 200, `audience_ready`.
- Kural: `city eq İstanbul` ve `add_to_cart occurred 30` ve `purchase not_occurred 30`. Sayılar: 234 eşleşen, 120 SMS, 157 email.
- **Açık sorun:** bu #4'ün reddedilen alternatifidir. #4'e göre doğru kural `add_to_cart occurred_without_later purchase 30`; aynı veride 286 / 150 / 179. Model 52 kişiyi dışarıda bıraktı (30 gün içinde sepete eklemeden önce alışveriş yapmış olanlar). Validator bunu göremez: kural geçerli, anlamı yanlış. İlk denemede prompt değiştirilmedi.

### Örnek brief, prompt `segment-v2` (2026-12-03, tek çağrı, SDK retry 0)

Eval yapılmadı (kullanıcı kararı), bu yüzden prompt burada değişti: `PromptRules`'a `not_occurred` ve `occurred_without_later` karşılaştırması ve çalışılmış örnek eklendi. DSL'de yalnız iki olay olduğundan örnek whitelist dışı bir çiftle (kitap ödünç alma ve iade) yazıldı; prompt bu adların geçersiz olduğunu söyler, şema enum'u zaten izin vermez.

- `claude-haiku-5-5`, `end_turn`, 2221 ms, 3558 input / 133 output token. Repair çalışmadı. HTTP 200.
- Kural: `city eq İstanbul` ve `add_to_cart occurred_without_later purchase 30`. Sayılar 286 / 150 / 179; referansla aynı. **Bir denemede bir tuttu**; bu, sorunun çözüldüğünü göstermez.
- **Bilinen kusur, düzeltilmedi:** `unsupported_criteria`'ya kriter olmayan bir madde gelebilir. Örnek: "Kampanya gönderimi (mesaj içeriği ve kanal, kitle kuralı değil)". Validator yalnız biçimi denetler; kullanıcı bunu desteklenmeyen kriter diye görür. Önceki denemede (`segment-v1`) liste boştu. Prompt'a bunun için dokunulmadı.

### 2.6 Parça 2 dokümanları, kararları, reviewer

**Kararlar ve dokümanlar**
- `DECISIONS.md`: model, thinking ve effort seçimi; fallback kapalı; SDK retry ayarı.
- `DECISIONS.md`: raw_output DB'de tutulur, log'a yazılmaz.
- `docs/architecture.md`: `llm_calls` yeni kolonlar, repair akışı, 504.
- `docs/plan.md`: D3 → kalan işler notuyla: frontend. Eval yapılmadı, yerine smoke script gelecek.

**Reviewer**
- Stop hook yeşil olunca, commit'ten önce reviewer agent çalıştırılır. Prompt'a şunlar girer:
  - slice id `D3` ve parça `2`
  - yalnız Parça 2'nin diff'i (taban: 1b commit'i)
  - değişen dosya listesi
- Bulgular kullanıcıya raporlanır. Yalnız kabul edilenler düzeltilir.
- `docs/lessons.md`'ye yeni satırlar eklenir, her birinde `Önlem:`.

**Kapanış**
- `make verify` yeşil, ardından tek commit.
- Türkçe kısa özet. Gerçek key ile denenmeyenler açıkça yazılır:
  - Haiku'nun gerçek çıktı kalitesi
  - refusal ve max_tokens için gerçek gövdeler
  - cache token'ları
  - injection direnci

## Kritik dosyalar

**Parça 1a**
- `backend/internal/segment/{vocabulary.go,cities.go,rule.go,parse.go}` ve testleri
- `.claude/agents/test-writer.md`
- `DECISIONS.md`, `docs/lessons.md`, bu dosya

**Parça 1b**
- `backend/internal/llm/{llm.go,mock/}`
- `backend/internal/segmentgen/`
- `backend/internal/campaign/transition.go`
- `backend/internal/httpapi/{campaigns.go,router.go}`
- `backend/cmd/server/main.go`
- `backend/migrations/00002_campaigns.sql`
- `docker-compose.yml`, `.env.example`
- `backend/security-gates.min`
- dokümanlar

**Parça 2**
- `backend/internal/llm/claude/` ve `testdata/`
- `backend/internal/segmentgen/`
- `backend/migrations/00003_llm_calls.sql`
- `backend/go.mod`, `backend/go.sum`
- `docker-compose.yml`, `.env.example`
- `backend/security-gates.min`
- dokümanlar

**Yeniden kullanılanlar**
- `segment.Parse`, `segment.Count` ve `Counts`, `segment.LoadCities`, `segment.OutputSchema`, `segment.PromptRules`
- `segment.MaxBodyBytes`
- `httpapi.writeJSON`, `isTimeout`, `segmentErrorsResponse`
- `storetest.NewDB`, `store.Migrate`
- `seedtest.SampleBriefAudienceSQL`
- `check-guards.sh` kuralları
