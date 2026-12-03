# Mimari

Kararların gerekçesi `DECISIONS.md`'de; bu dosya sistemin nasıl kurulduğunu anlatır.

## Servisler (docker compose)

| Servis | Görev |
|---|---|
| `postgres` | Uygulama verisi ve gönderim kuyruğu |
| `postgres-test` | Testler için ayrı instance (tmpfs, ayrı port); `make verify` kaldırır |
| `migrate` | Tek seferlik: migration'lar, DB boşsa deterministik seed. `api` ve `worker` bunu `service_completed_successfully` ile bekler |
| `api` | REST API, içerik stream'i, dashboard SSE, `/metrics`, `/healthz`, `/readyz` |
| `worker` | Kuyruk tüketici, kanal rate limiter'ı, retry. Tek replica. Kendi `/metrics` ve `/healthz` endpoint'leri |
| `mock-provider` | `POST /sms`, `POST /email`. Env ile ayarlanan hata, gecikme ve 429 oranı. `Idempotency-Key` ile dedupe. `GET /received` ile aldıklarını döner |
| `web` | Vue build'i nginx ile servis edilir; `/api` proxy'lenir (SSE için `proxy_buffering off`) |

- `api`, `worker`, `migrate` aynı Go binary'sinin subcommand'larıdır: `server api|worker|migrate|seed`. `mock-provider` ayrı binary.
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
`id`, `brief`, `status`, `segment_rule` (jsonb), `unsupported_criteria` (jsonb), `matched_count`, `sms_eligible_count`, `email_eligible_count`, `created_at`, `updated_at`, `approved_at`, `cancelled_at`.

- `CHECK (status IN ('draft', 'audience_ready', 'content_ready', 'sending', 'completed', 'cancelled'))`
- Şu an (`00002_campaigns.sql`, D3 1b) yalnız `draft` ve `audience_ready` izinli; `approved_at` ve `cancelled_at` henüz yok. Sonraki dilimler kendi migration'ı ile genişletir.
- `CHECK (brief ~ '\S')`: boş brief yazılamaz.

### `campaign_contents`
Kampanya başına tek satır: `campaign_id` (PK, FK), `sms_body`, `email_subject`, `email_preheader`, `email_body`, `source` (`llm` | `edited`), `updated_at`.

### `llm_calls`
Her Claude çağrısı ve her repair denemesi: `campaign_id`, `kind` (`segment` | `content`), `attempt`, `model`, `prompt_version`, `raw_output`, `stop_reason`, `validation_errors` (jsonb), `passed`, `error_kind`, `latency_ms`, `input_tokens`, `output_tokens`, `created_at`. `attempt` 1 ilk çağrı, 2 repair. Transport hatasında `raw_output` ve `stop_reason` boş, `error_kind` doludur. Index `(campaign_id, created_at)`. Satır yazılamazsa cevap kullanılmaz (DECISIONS #61).

### `messages`
Onay anındaki snapshot, gönderim kuyruğu ve idempotency kaydı aynı tablodur.

`id`, `campaign_id`, `channel`, `user_id`, `rendered_subject`, `rendered_body`, `status`, `attempts`, `next_attempt_at`, `locked_until`, `claim_id`, `last_error`, `provider_message_id`, `sent_at`.

- `UNIQUE (campaign_id, channel, user_id)`: idempotency anahtarı.
- `CHECK (channel IN ('sms', 'email'))`
- `CHECK (status IN ('queued', 'sending', 'sent', 'failed', 'cancelled'))`
- `CHECK (channel <> 'sms' OR char_length(rendered_body) <= 160)`: `char_length` code point sayar, Go'daki rune sayımıyla aynı.
- `CHECK (channel <> 'email' OR char_length(rendered_subject) <= 80)`
- Partial index `(next_attempt_at) WHERE status = 'queued'`: claim sorgusu.
- Index `(campaign_id, status)`: dashboard sayımı.

## Kampanya durum makinesi

```
draft ──segment ok──▶ audience_ready ──content ok──▶ content_ready ──approve──▶ sending ──▶ completed
  ▲                          │                           │  ▲ edit (yeniden doğrulanır)  │
  └──────── brief edit ──────┴───────────────────────────┘  └──┘                         └─cancel─▶ cancelled
```

- Geçişler tek fonksiyondan: `UPDATE campaigns SET status = $to WHERE id = $1 AND status = $from`. Etkilenen satır 0 ise 409.
- Ayrı bir `approved` durumu yok: onay transaction'ı snapshot'ı yazar ve doğrudan `sending`'e geçer.
- `completed`: kampanyada `queued` ya da `sending` mesaj kalmadığında. `failed` mesaj sayısı ayrıca gösterilir.
- LLM hatası durumu değiştirmez; hata `llm_calls`'a ve response'a yazılır.

## Bir brief'in gönderime kadar yolu

1. **Kampanya.** `POST /api/campaigns {brief}` → `draft`. Yanıtlar: 201 `{id, status}`, 400 `invalid_body`, 413 `body_too_large` (gövde 8 KiB üstü), 422 `brief_empty` | `brief_too_long` (2000 rune üstü) | `brief_invalid` (kontrol karakteri), 500 `internal_error`, 504 `timeout`.
2. **Segment.** `POST /api/campaigns/:id/segment`
   - Claude stream'siz, structured output ile çağrılır.
   - Çıktı parse edilir, DSL doğrulanır (alan/operatör whitelist'i, derinlik limiti, değer aralıkları).
   - Geçersizse hata listesiyle tek bir otomatik repair çağrısı yapılır. `refusal` ve `max_tokens` repair'a girmez, doğrudan raporlanır.
   - Kural parametreli SQL'e derlenir, üç sayı hesaplanır → `audience_ready`.
   - `draft` ve `audience_ready` durumunda çağrılabilir; `audience_ready`'de yeniden üretir, kural ve sayılar değişir. Hata durumu ve önceki kuralı değiştirmez.
   - Yanıtlar (hata gövdesi `{error: "<kod>"}` ve varsa ek alanlar):
     - 200 `{campaign_id, status, rule, unsupported_criteria, matched, sms_eligible, email_eligible}`
     - 400 `unknown_mock_scenario` (yalnız mock modda)
     - 404 `campaign_not_found`
     - 409 `campaign_status_conflict`
     - 422 `segment_invalid` + `errors: [{path, code, message}]`. `$` ile başlayan yol kuralın içi, `proposal` ile başlayan yol kuralı taşıyan zarftır.
     - 422 `brief_needs_criteria` + `reason: too_vague|everyone` + `unsupported_criteria`
     - 502 `llm_refusal` | `llm_max_tokens` | `llm_unavailable`
     - 504 `timeout`
     - 500 `internal_error`
   - Handler süresi 60 saniye. `LLM_MODE=mock` iken `X-LLM-Mock-Scenario` header'ı o isteğin mock senaryosunu seçer; claude modda header okunmaz.
   - Çağrı ve repair birlikte 50 saniyelik tek bir bütçeyi paylaşır; süre dolarsa 504 `timeout` (DECISIONS #58). Repair'de de önce `stop_reason`'a bakılır; repair çıktısı da geçersizse 422 `segment_invalid`, hata listesi son çıktınındır. `llm_calls` satırı yazılamazsa 500.
   - Sayım tek başına da çağrılabilir (D2): `POST /api/segments/count`, gövde kural JSON'u. Yanıtlar: 200 `{matched, sms_eligible, email_eligible}`, 422 `{errors: [{path, code, message}]}`, 413 (gövde 16 KiB üstü), 504 (statement timeout ya da istek iptali), 500 (diğer DB hataları, detay yalnız log'da).
3. **İçerik.** `POST /api/campaigns/:id/content` (`text/event-stream` yanıt; istemci `fetch` + `ReadableStream` ile okur)
   - Backend Claude stream'ini streaming JSON decoder'dan geçirir ve alan bazlı event'ler yollar: `delta {field, text}`, sonunda `result {content, errors}` ya da `error`.
   - İstemci bağlantıyı keserse context iptal olur, Claude stream'i kapanır, hiçbir şey kaydedilmez.
   - Stream bitince tam doğrulama: değişken whitelist'i, fallback'li template uzunluğu. Geçerliyse → `content_ready`.
   - Geçersizse ihlaller alan bazında gösterilir; kullanıcı düzenler ya da "Claude'a düzelttir" ile hata listesini içeren repair çağrısını tetikler.
4. **Düzenleme.** `PUT /api/campaigns/:id/content` aynı validator'dan geçer.
5. **Onay.** `POST /api/campaigns/:id/approve`, tek transaction:
   - Kampanya satırı kilitlenir (`FOR UPDATE`).
   - Derlenmiş segment sorgusu kanal izni filtresiyle çalışır.
   - Mesaj her alıcı için render edilir ve kanal limitine göre kontrol edilir.
   - Limit aşan alıcı varsa rollback ve `422 {overflow_count}`.
   - Yoksa `messages` satırları `queued` olarak eklenir, kampanya `sending` olur.
6. **Gönderim (worker).**
   - Kanal başına batch claim: `FOR UPDATE SKIP LOCKED`, `status = 'sending'`, `locked_until = now() + lease`, yeni `claim_id`.
   - Her mesaj kanal limiter'ından geçer (retry'lar dahil).
   - Provider'a `Idempotency-Key: {campaign_id}:{channel}:{user_id}` ile gönderilir.
   - Sonuç yalnız `claim_id` hâlâ bu tura aitse yazılır.
   - 2xx → `sent`.
   - 429 → kanal `Retry-After` kadar duraklatılır, mesaj deneme sayısı artmadan `queued`'a döner.
   - 5xx ya da timeout → deneme sayısı artar, backoff + jitter ile `next_attempt_at`.
   - Diğer 4xx ya da deneme sayısı dolarsa → `failed`.
   - `locked_until`'ı geçmiş `sending` mesajlar yeniden claim edilir.
7. **İptal.** `POST /api/campaigns/:id/cancel`: `queued` mesajlar `cancelled` olur; `sending` olanlar tamamlanır.
8. **Takip.** `GET /api/campaigns/:id/events` (SSE): api `messages`'ı `GROUP BY channel, status` ile yaklaşık saniyede bir okur, değişiklik varsa push eder.

## Gönderim zamanlama kuralları

- **Rate limiter:** kanal başına token bucket, `rate + burst ≤ 100`. Varsayılan rate 95/s, burst 5; böylece herhangi bir 1 saniyelik pencerede en fazla 100 mesaj çıkar. Limiter tüm kampanyalar için ortaktır.
- **Süreler:** `lease ≥ batch_size / rate + provider_timeout + pay`. Varsayılanlar: batch 50, provider timeout 5s, lease 30s. Provider timeout her zaman lease'ten kısadır; aksi halde lease dolan bir mesaj ilk istek sürerken ikinci kez claim edilip gönderilebilir.
- **Garanti:** worker tarafı at-least-once'tır (timeout'ta provider'ın mesajı alıp almadığı bilinmez). "İki kez gitmez" garantisi provider'ın `Idempotency-Key` ile dedupe etmesiyle tamamlanır.
