# API sözleşmesi

Frontend ve backend bu dosyaya göre yazılır. Frontend tipleri `frontend/src/api/contract.ts` içinde bu sözleşmeden çıkarılır; sözleşme değişirse ikisi birlikte değişir.

```
All error bodies: {"error":"<code>"} plus the extra fields named below.
errors is always an array, empty or not, never null. The frontend shows its own text for errors[].code; message is for logs and tools.
Any endpoint: 400 invalid_body (unreadable or too large; POST /api/campaigns takes 64 KiB), 404 campaign_not_found, 500 internal_error.

Status values: draft, audience_ready, content_ready, sending, completed, failed.

GET /api/mode
  200 {"llm_mode": "mock" | "claude"}

POST /api/campaigns   body {"brief": string}
  201 {"id": number, "status": "draft"}
  422 brief_empty | brief_too_long (over 2000 characters) | brief_invalid

POST /api/campaigns/{id}/segment
  allowed in draft, audience_ready, content_ready; in content_ready it clears the content and status returns to audience_ready
  200 {"campaign_id", "status": "audience_ready", "rule": object (opaque), "unsupported_criteria": string[], "matched": number, "sms_eligible": number, "email_eligible": number}
  422 {"error":"segment_invalid", "errors":[{"path","code","message"}]}
  422 {"error":"brief_needs_criteria", "reason":"too_vague"|"everyone", "unsupported_criteria": string[]}
  409 campaign_status_conflict
  502 llm_refusal | llm_max_tokens | llm_unavailable
  504 timeout
  400 unknown_mock_scenario (mock mode only: the X-LLM-Mock-Scenario header names no scenario)

POST /api/campaigns/{id}/content
  allowed in audience_ready, content_ready (regenerates)
  200 {"campaign_id", "status": "content_ready", "sms": {"body": string}, "email": {"subject": string, "preheader": string, "body": string}}
  422 {"error":"content_invalid", "errors":[{"path","code","message"}]}; status does not change
  texts are templates: {{first_name}}, {{last_name}}, {{city}}; the backend fills them per recipient
  409 campaign_status_conflict; 502, 504 and 400 unknown_mock_scenario as above

POST /api/campaigns/{id}/approve
  allowed only in content_ready; a second call returns 409
  202 {"campaign_id", "status": "sending"}
  422 {"error":"recipient_overflow", "overflow_count": number}; status stays content_ready
  422 audience_empty (no eligible recipient on either channel); status stays content_ready
  409 campaign_status_conflict

GET /api/campaigns/recent
  the newest 20 campaigns, newest first; an empty list is [], never null
  200 {"campaigns": [{"id", "brief_start": string, "status", "created_at": RFC 3339 string, "delivery": as in GET /api/campaigns/{id}}]}
  brief_start is the brief on one line, cut to 80 characters plus "…" when it is longer

GET /api/campaigns/{id}
  200 {"id", "brief", "status", "rule": object|null, "unsupported_criteria": string[], "matched": number|null, "sms_eligible": number|null, "email_eligible": number|null,
       "content": {"sms": {"body"}, "email": {"subject","preheader","body"}} | null,
       "delivery": {"sms": {"total","queued","sent","failed"}, "email": {"total","queued","sent","failed"}} | null}
  delivery is null before approve. Poll every 2 seconds while status is "sending"; stop on "completed" or "failed".
  In delivery, messages being sent count as queued; total = queued + sent + failed.
  When the queue is empty, status becomes "completed" if at least one message was sent, "failed" if none was.
```

## İlk metne sonradan eklenenler

Sözleşmenin ilk metni şu konularda boş ya da kararlarla çelişkiliydi; eklemeler kullanıcıya sorularak yapıldı (2026-12-03):

- `content_invalid`: doğrulamadan geçmeyen içerik (DECISIONS #25, CLAUDE.md invariant 2).
- `recipient_overflow`: kanal limitini aşan alıcılar (DECISIONS #11).
- `audience_empty`: iki kanalda da uygun alıcı yok.
- `email.preheader` (DECISIONS #13).
- `failed` durumunun tanımı ve `delivery` sayılarının toplamı.
- `GET /api/campaigns/recent` (DECISIONS #77): geçmiş kampanya listesi. Liste yolu `GET /api/campaigns` değildir; o yol yalnız POST kabul eder ve testle 405'e sabittir.
- `GET /api/mode` (DECISIONS #77): arayüz mock modu "Örnek veri" chip'iyle gösterir; yanıt alınamazsa chip gösterilmez.
- `timeout`: model zaman aşımı her yerde 504'tür; modelin kendi zaman aşımı yanıtı (`timeout_error`) da buna girer. Arayüz yine koda bakar, çünkü proxy'nin 504'ü bu gövdeyi taşımaz.
- `invalid_body`: gövde sınırı (DECISIONS #66). Proxy'nin kendi 413 yanıtı da arayüzde bu hata olarak gösterilir.
- İçerik şablondur (DECISIONS #12): arayüz yer tutucuları örnek bir alıcıyla gösterir, karakteri şablondan sayar. Backend ise sınırı fallback değerleriyle doldurulmuş metne uygular.
- `errors` hiçbir yanıtta `null` olmaz. `errors[].code` değerleri: `duplicate_key`, `empty`, `empty_group`, `invalid_character`, `invalid_json`, `invalid_type`, `invalid_utf8`, `invalid_value`, `missing_key`, `out_of_range`, `outcome_mismatch`, `root_not_group`, `too_deep`, `too_large`, `too_long`, `too_many_conditions`, `too_many_values`, `trailing_data`, `unfilled_placeholder`, `unknown_attribute`, `unknown_city`, `unknown_event`, `unknown_key`, `unknown_link`, `unknown_node`, `unknown_operator`, `unknown_variable`. `message` İngilizcedir ve çevrilmez; arayüz koda göre Türkçe metin gösterir, tanımadığı kodda genel bir metne döner.
- `unknown_mock_scenario`: yalnız mock modda, header'ı gönderen araç görür (DECISIONS #57).
