# Mimari

Kararların gerekçesi `DECISIONS.md`'de; bu dosya sistemin nasıl kurulduğunu anlatır.

## Servisler (docker compose)

| Servis | Görev |
|---|---|
| `postgres` | Uygulama verisi ve gönderim kuyruğu |
| `postgres-test` | Testler için ayrı instance (tmpfs, ayrı port); `make verify` kaldırır |
| `migrate` | Tek seferlik: migration'lar, DB boşsa deterministik seed. `api` bunu `service_completed_successfully` ile bekler |
| `api` | REST API, `/healthz`, `/readyz` (`/metrics` D8'de). Aynı süreçte worker: kuyruk tüketici, kanal başına ticker, retry. Tek replica (DECISIONS #22) |
| `mock-provider` | `POST /sms`, `POST /email`. Env ile ayarlanan hata oranı ve gecikme. `Idempotency-Key` ile dedupe. `GET /received` ile aldıklarını döner. Host'a port açmaz (DECISIONS #72) |
| `web` | Vue build'i nginx ile servis edilir; `/api` proxy'lenir |

- `api` ve `migrate` aynı Go binary'sinin subcommand'larıdır: `server api|migrate|seed`. `seed -reset` (`make reset-data`) kampanyaları ve mesajları silip seed'i tek transaction'da yeniler. `mock-provider` ayrı binary, aynı imaj.
- LLM bir servis değil, süreç içi bir interface: `claude` ve `mock` implementasyonları.

## Veri modeli

### `users`
`id`, `first_name`, `last_name`, `email` (null olabilir), `phone` (null olabilir), `city`, `sms_opt_in`, `email_opt_in`, `created_at`.

- `UNIQUE (email)`
- `CHECK (phone ~ '^\+[1-9][0-9]{7,14}$')`

### `user_events`
`id`, `user_id` (FK), `type`, `occurred_at`.

- `CHECK (type IN ('add_to_cart', 'purchase'))`
- Index `(user_id, type, occurred_at)`: "sepete ekledi, sonrasında satın almadı" koşulu `EXISTS` / `NOT EXISTS` ile buradan sorgulanır.

### `campaigns`
`id`, `brief`, `status`, `segment_rule` (jsonb), `unsupported_criteria` (jsonb), `matched_count`, `sms_eligible_count`, `email_eligible_count`, `created_at`, `updated_at`, `approved_at`.

- `CHECK (status IN ('draft', 'audience_ready', 'content_ready', 'sending', 'completed', 'failed'))`
- `CHECK (brief ~ '\S')`: boş brief yazılamaz.

### `campaign_contents`
Kampanya başına tek satır: `campaign_id` (PK, FK), `sms_body`, `email_subject`, `email_preheader`, `email_body`, `updated_at`. Hiçbir alan boş olamaz. Segment `content_ready` durumunda yeniden üretilince satır silinir (DECISIONS #65).

### `llm_calls`
Her Claude çağrısı ve her repair denemesi: `campaign_id`, `kind` (`segment` | `content`), `attempt`, `model`, `prompt_version`, `raw_output`, `stop_reason`, `validation_errors` (jsonb), `passed`, `error_kind`, `latency_ms`, `input_tokens`, `output_tokens`, `created_at`. `attempt` 1 ilk çağrı, 2 repair. Transport hatasında `raw_output` ve `stop_reason` boş, `error_kind` doludur. Index `(campaign_id, created_at)`. Satır yazılamazsa cevap kullanılmaz (DECISIONS #61).

### `messages`
Onay anındaki snapshot, gönderim kuyruğu ve idempotency kaydı aynı tablodur.

`id` (uuidv7, provider'a giden anahtar), `campaign_id`, `channel`, `user_id`, `recipient`, `rendered_subject`, `rendered_preheader`, `rendered_body`, `status`, `attempts`, `next_attempt_at`, `locked_until`, `claim_id`, `last_error`, `provider_message_id`, `sent_at`.

- `UNIQUE (campaign_id, channel, user_id)`: alıcı ve kanal başına tek satır (DECISIONS #14).
- `CHECK (channel IN ('sms', 'email'))`
- `CHECK (status IN ('queued', 'sending', 'sent', 'failed'))`
- `CHECK (channel <> 'sms' OR char_length(rendered_body) <= 160)`: `char_length` code point sayar, Go'daki rune sayımıyla aynı.
- `CHECK (char_length(rendered_subject) <= 80)`; konu ve preheader yalnız email'de ve orada zorunlu.
- `claim_id` ve `locked_until` yalnız `sending` satırda dolu.
- Partial index `(channel, next_attempt_at) WHERE status = 'queued'`: claim sorgusu; `(locked_until) WHERE status = 'sending'`: lease recovery.
- Index `(campaign_id, status)`: dashboard sayımı.

## Kampanya durum makinesi

```
draft ──segment──▶ audience_ready ──content──▶ content_ready ──approve──▶ sending ──▶ completed | failed
```

- Yeniden üretim: segment `audience_ready`'de, content `content_ready`'de çağrılınca durum aynı kalır. Segment `content_ready`'de çağrılınca içerik silinir ve durum `audience_ready` olur.
- Geçişler tek fonksiyondan: `UPDATE campaigns SET status = $to WHERE id = $1 AND status = $from`. Etkilenen satır 0 ise 409.
- Ayrı bir `approved` durumu yok: onay transaction'ı snapshot'ı yazar ve doğrudan `sending`'e geçer.
- Tek istisna bitiştir: `FinishDelivered`, aynı `WHERE status = 'sending'` koşuluyla tek UPDATE'te tüm biten kampanyaları geçirir (DECISIONS #71). Kampanyada `queued` ya da `sending` mesaj kalmayınca: en az bir mesaj `sent` ise `completed`, hiç yoksa `failed`. İptal ve içerik düzenleme yok (DECISIONS #17, #65).
- LLM hatası durumu değiştirmez; hata `llm_calls`'a ve response'a yazılır.

## Bir brief'in gönderime kadar yolu

1. **Kampanya.** `POST /api/campaigns {brief}` → `draft`. Yanıtlar: 201 `{id, status}`, 400 `invalid_body` (64 KiB üstü gövde dahil), 422 `brief_empty` | `brief_too_long` (2000 rune üstü) | `brief_invalid` (kontrol karakteri), 500 `internal_error`.
2. **Segment.** `POST /api/campaigns/:id/segment`
   - Claude stream'siz, structured output ile çağrılır.
   - Çıktı parse edilir, DSL doğrulanır (alan/operatör whitelist'i, derinlik limiti, değer aralıkları).
   - Geçersizse hata listesiyle tek bir otomatik repair çağrısı yapılır. `refusal` ve `max_tokens` repair'a girmez, doğrudan raporlanır.
   - Kural parametreli SQL'e derlenir, üç sayı hesaplanır → `audience_ready`.
   - `draft`, `audience_ready` ve `content_ready` durumunda çağrılabilir; yeniden üretimde kural ve sayılar değişir, `content_ready`'de içerik silinir ve durum `audience_ready` olur. Hata durumu, önceki kuralı ve içeriği değiştirmez.
   - Yanıtlar (hata gövdesi `{error: "<kod>"}` ve varsa ek alanlar):
     - 200 `{campaign_id, status, rule, unsupported_criteria, matched, sms_eligible, email_eligible}`
     - 400 `unknown_mock_scenario` (yalnız mock modda)
     - 404 `campaign_not_found`
     - 409 `campaign_status_conflict`
     - 422 `segment_invalid` + `errors: [{path, code, message}]` (hiçbir zaman `null` değil). `$` ile başlayan yol kuralın içi, `proposal` ile başlayan yol kuralı taşıyan zarftır.
     - 422 `brief_needs_criteria` + `reason: too_vague|everyone` + `unsupported_criteria`
     - 502 `llm_refusal` | `llm_max_tokens` | `llm_unavailable`
     - 504 `timeout`; modelin kendi zaman aşımı yanıtı (504, 408 ya da `timeout_error`) dahil
     - 500 `internal_error`
   - Handler süresi 60 saniye. `LLM_MODE=mock` iken `X-LLM-Mock-Scenario` header'ı o isteğin mock senaryosunu seçer; claude modda header okunmaz.
   - Mock cevap `LLM_MOCK_DELAY` kadar bekler (compose'da 1s, testlerde ve smoke'ta 0). Geçerli içerik üç hazır varyant arasında döner, segment cevabı sabittir. `GET /api/mode` → 200 `{llm_mode}`; arayüz mock modda açıklamalı "Örnek veri" chip'ini gösterir (DECISIONS #77).
   - Çağrı ve repair birlikte 50 saniyelik tek bir bütçeyi paylaşır; süre dolarsa 504 `timeout` (DECISIONS #58). Repair'de de önce `stop_reason`'a bakılır; repair çıktısı da geçersizse 422 `segment_invalid`, hata listesi son çıktınındır. `llm_calls` satırı yazılamazsa 500.
   - Sayım tek başına da çağrılabilir (D2): `POST /api/segments/count`, gövde kural JSON'u. Yanıtlar: 200 `{matched, sms_eligible, email_eligible}`, 422 `{errors: [{path, code, message}]}`, 413 (gövde 16 KiB üstü), 504 (statement timeout ya da istek iptali), 500 (diğer DB hataları, detay yalnız log'da).
3. **İçerik.** `POST /api/campaigns/:id/content`
   - Claude stream'siz, structured output ile çağrılır. Brief, kullanıcı mesajındaki JSON nesnesinin bir alanıdır (DECISIONS #64).
   - Çıktı parse edilir ve doğrulanır: uzunluk limitleri, boş alan, değişken whitelist'i, doldurulmamış yer tutucu, brief'te olmayan link (DECISIONS #63).
   - Geçersizse hata listesiyle repair modeline tek bir çağrı yapılır. Yine geçersizse 422; durum ve önceki içerik değişmez.
   - Geçerliyse içerik ve `content_ready` tek transaction'da yazılır. `audience_ready` ve `content_ready` durumunda çağrılabilir.
   - Yanıtlar:
     - 200 `{campaign_id, status, sms: {body}, email: {subject, preheader, body}}`
     - 422 `content_invalid` + `errors: [{path, code, message}]`
     - 409 `campaign_status_conflict` (kitle yok ya da durum çağrı sırasında değişti)
     - 400 `unknown_mock_scenario`, 404, 502, 504 ve 500 segmentteki gibi. Süre bütçesi de aynıdır (DECISIONS #58).
4. **Okuma.** `GET /api/campaigns/:id`
   - 200 `{id, brief, status, rule, unsupported_criteria, matched, sms_eligible, email_eligible, content, delivery}`. Henüz olmayan alan `null`, `unsupported_criteria` boş listedir. `delivery` onaydan önce `null`.
   - 404 `campaign_not_found`, 500 `internal_error`.
5. **Onay.** `POST /api/campaigns/:id/approve`, tek transaction:
   - Kampanya satırı kilitlenir (`FOR UPDATE`).
   - İçerik ve kural yeniden doğrulanır; derlenmiş segment sorgusu kanal izni filtresiyle çalışır.
   - Mesaj her alıcı için render edilir ve kanal limitine göre kontrol edilir.
   - Kitle boşsa ya da limit aşan alıcı varsa rollback; durum `content_ready` kalır.
   - Yoksa `messages` satırları `queued` olarak eklenir, kampanya `sending` olur (DECISIONS #68).
   - Yanıtlar: 202 `{campaign_id, status}`, 404 `campaign_not_found`, 409 `campaign_status_conflict`, 422 `recipient_overflow` + `overflow_count`, 422 `audience_empty`, 500 `internal_error`.
6. **Gönderim (worker).**
   - Kanal başına batch claim, tek autocommit ifade: `FOR UPDATE SKIP LOCKED`, `status = 'sending'`, `locked_until = now() + lease`, yeni `claim_id`. Provider çağrılırken satır kilidi yoktur.
   - Her mesaj kanalın ticker'ını bekler (retry'lar dahil).
   - Provider'a `Idempotency-Key: {messages.id}` ile gönderilir.
   - Sonuç yalnız `claim_id` hâlâ bu tura aitse yazılır; DB hatasında yazım yeniden denenir.
   - 200 ve `message_id` → `sent`. Yalnız 200 başarı sayılır; başka bir 2xx geçici hatadır ve 5xx gibi yeniden denenir (DECISIONS #78).
   - 429 → kanal `Retry-After` kadar duraklatılır, mesaj deneme sayısı artmadan `queued`'a döner.
   - 5xx ya da timeout → deneme sayısı artar, backoff + jitter ile `next_attempt_at`.
   - Diğer 4xx ya da deneme sayısı dolarsa → `failed`.
   - `locked_until`'ı geçmiş `sending` mesajlar açılışta ve 5 saniyede bir `queued`'a döner.
   - Kampanya bitişi her partiden sonra, 5 saniyede bir ve açılışta kontrol edilir (DECISIONS #71).
7. **Takip.** Durum `sending` iken istemci `GET /api/campaigns/:id`'yi iki saniyede bir sorgular, `completed` ya da `failed` olunca durur. `delivery` sayıları `messages` üzerinde `GROUP BY channel, status` sorgusudur; `sending` mesaj `queued` sayılır, `total = queued + sent + failed`. Kampanya kimliği adrestedir (`?campaign=<id>`); sayfa yenilenince arayüz aynı uçtan kampanyayı ve gönderim durumunu geri okur.
8. **Geçmiş.** `GET /api/campaigns/recent` → 200 `{campaigns: [{id, brief_start, status, created_at, delivery}]}`, en yeni 20 kampanya, en yeni önce; 500 `internal_error`. Sayılar tek sorguda okunur ve takipteki gibi sayılır; onaydan önce `delivery` `null`. Arayüz ilk beşini sol menüde, hepsini `?view=campaigns` görünümünde gösterir; listeyi kampanya ya da durumu değişince, görünüm açılınca ve listede `sending` kampanya varken iki saniyede bir yeniden okur (DECISIONS #77).

## Gönderim zamanlama kuralları

- **Hız sınırı:** kanal başına tek ticker, 95/s; herhangi bir 1 saniyelik pencerede en fazla 100 mesaj çıkar (DECISIONS #30). Tüm kampanyalar için ortaktır.
- **Süreler:** `lease ≥ batch_size / rate + provider_timeout + pay`. Varsayılanlar: batch 50, provider timeout 5s, lease 30s. Provider timeout her zaman lease'ten kısadır; aksi halde lease dolan bir mesaj ilk istek sürerken ikinci kez claim edilip gönderilebilir.
- **Garanti:** worker tarafı at-least-once'tır (timeout'ta provider'ın mesajı alıp almadığı bilinmez). "İki kez gitmez" garantisi provider'ın `Idempotency-Key` ile dedupe etmesiyle tamamlanır.
