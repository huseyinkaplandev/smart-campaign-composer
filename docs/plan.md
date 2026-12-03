# Dilim planı

Her dilim ayrı bir oturumda yapılır, uçtan uca çalışır ve testiyle biter. Dilim sonunda `make verify` yeşil olmalı ve reviewer agent diff'i incelemiş olmalı.

Durum değerleri: `bekliyor`, `devam ediyor`, `tamam`.

| # | Dilim | Uçtan uca görünen | Test | Durum |
|---|---|---|---|---|
| D1 | İskelet, seed, CI | `docker compose up` ile migrate + deterministik seed (~5 bin kullanıcı), web açılır, `/healthz` ve `/readyz` çalışır. Makefile (`test`, `verify`), `.env.example`, GitHub Actions'ta `make verify` | readyz handler; seed sayıları; örnek brief'in kitlesi boş değil | tamam |
| D2 | Segment DSL | Elle verilen kural JSON'u API'den üç sayı döndürür | Validator table testleri, injection denemeleri, compile golden testleri, sonucun elle yazılmış SQL ile aynı olması | tamam |
| D3 | LLM ile segment | Brief'ten okunabilir kural, üç sayı ve desteklenmeyen kriterler | Mock senaryolar (geçerli, bozuk JSON, repair sonrası geçerli, repair de başarısız); Claude adaptörü httptest + kayıtlı yanıtlar (refusal, max_tokens dahil); `llm_calls` kaydı. Eval yapılmadı; yerine smoke script gelecek (#29) | devam ediyor (1a, 1b ve 2 tamam; kalan: frontend ekranı; eval yapılmadı, yerine smoke script gelecek (#29); plan `docs/d3-plan.md`) |
| D4 | İçerik stream'i | İçerik alan alan akar; canlı karakter sayacı, GSM-7/UCS-2 bilgisi; ihlal gösterimi ve "Claude'a düzelttir" | Decoder chunk sınırları ve escape'ler; template validator; Claude stream adaptörü kayıtlı stream ile (max_tokens dahil); mock stream ile handler | bekliyor |
| D5 | Düzenleme ve onay | Örnek alıcılarla önizleme, düzenleme, onay; limit aşımında red ve kişi sayısı | Çift onayda 409; aşımda red; izin filtresi; snapshot sayısının gösterilen sayıya eşit olması | bekliyor |
| D6 | Gönderim, mutlu yol | Onay → worker → mock provider (hep 200) → `sent` | Entegrasyon: provider'a gidenler snapshot'a eşit, tekrar yok | bekliyor |
| D7 | Gönderim hata yolları | Provider hata, gecikme ve 429 üretir; retry, kanal duraklatma, lease recovery, iptal | Fake clock ile kaydırmalı 1s pencerede en fazla 100 mesaj (retry dahil); 429 deneme sayısını tüketmez; timeout < lease; worker öldürülünce tekrar gönderim yok; iptal | bekliyor |
| D8 | Canlı dashboard | SSE ile canlı sayılar; `/metrics` | SSE handler event'leri; Prometheus formatı | bekliyor |
| D9 | Bağımsız review | Temiz bir oturum tüm repoyu brief, `DECISIONS.md` ve `CLAUDE.md`'ye göre inceler; bulgular düzeltilir | Bulgu listesi ve kapanışları | bekliyor |
| D10 | Teslim | README (kurulum, mimari özeti, yapılamayanlar: eval sonuç tablosu yapılmadı, yerine smoke script gelecek), `make e2e`, `ai-sessions/` | e2e: compose up → brief → `completed`, tekrar gönderim yok | bekliyor |

**D1 notu:** D2'nin compile sonucunu karşılaştıracağı referans SQL `backend/internal/seed/seedtest` içindeki `SampleBriefAudienceSQL` (D2'de oraya taşındı); seed çıktısı `goldenFingerprint` ile sabit, (eval yapılmadı, seed'e bağlı eval fixture'ı yok); `ANTHROPIC_API_KEY` artık hiçbir container'a gitmiyor, D3'te `api`'ye açıkça eklenmeli; yerel shell'de `NODE_ENV=production` olduğundan npm komutları `--include=dev` ister. D2'ye geçilebilir: evet.

**D5 notu:** Bilinmeyen şehir count endpoint'inde 200 ve 0 kişi döner (#54); bu D5'te ele alınacak.
