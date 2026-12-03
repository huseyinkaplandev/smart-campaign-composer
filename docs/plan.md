# Dilim planı

Her dilim ayrı bir oturumda yapılır, uçtan uca çalışır ve testiyle biter. Dilim sonunda `make verify` yeşil olmalı ve reviewer agent diff'i incelemiş olmalı.

Durum değerleri: `bekliyor`, `devam ediyor`, `tamam`.

| # | Dilim | Uçtan uca görünen | Test | Durum |
|---|---|---|---|---|
| D1 | İskelet, seed, CI | `docker compose up` ile migrate + deterministik seed (~5 bin kullanıcı), web açılır, `/healthz` ve `/readyz` çalışır. Makefile (`test`, `verify`), `.env.example`, GitHub Actions'ta `make verify` | readyz handler; seed sayıları; örnek brief'in kitlesi boş değil | tamam |
| D2 | Segment DSL | Elle verilen kural JSON'u API'den üç sayı döndürür | Validator table testleri, injection denemeleri, compile golden testleri, sonucun elle yazılmış SQL ile aynı olması | tamam |
| D3 | LLM ile segment | Brief'ten okunabilir kural, üç sayı ve desteklenmeyen kriterler | Mock senaryolar (geçerli, bozuk JSON, repair sonrası geçerli, repair de başarısız); Claude adaptörü httptest + kayıtlı yanıtlar (refusal, max_tokens dahil); `llm_calls` kaydı. Eval yapılmadı; yerine `make smoke` var (#29, #67) | devam ediyor (1a, 1b ve 2 tamam; kalan: frontend ekranı; eval yapılmadı, yerine `make smoke` var (#29, #67); plan `docs/d3-plan.md`) |
| D4 | İçerik üretimi ve kampanya okuma | `POST content` doğrulanmış SMS ve e-posta üretir, `GET campaign` kampanyayı sözleşmedeki biçimle döner; `make smoke` | Validator table testleri; tek repair; brief'in veri olarak gittiği güvenlik testi; mock senaryoları ile handler | devam ediyor (backend tamam; kalan: frontend ekranı) |
| D5 | Onay | Onay; limit aşımında red ve kişi sayısı | Çift onayda 409; aşımda red; izin filtresi; snapshot sayısının gösterilen sayıya eşit olması | bekliyor |
| D6 | Gönderim, mutlu yol | Onay → worker → mock provider (hep 200) → `sent` | Entegrasyon: provider'a gidenler snapshot'a eşit, tekrar yok | bekliyor |
| D7 | Gönderim hata yolları | Provider hata, gecikme ve 429 üretir; retry, kanal duraklatma, lease recovery; hiç mesaj gitmezse kampanya `failed` | Fake clock ile kaydırmalı 1s pencerede en fazla 100 mesaj (retry dahil); 429 deneme sayısını tüketmez; timeout < lease; worker öldürülünce tekrar gönderim yok | bekliyor |
| D8 | Canlı dashboard | İki saniyede bir sorguyla canlı sayılar; `/metrics` | `delivery` sayıları; Prometheus formatı | bekliyor |
| D9 | Bağımsız review | Temiz bir oturum tüm repoyu brief, `DECISIONS.md` ve `CLAUDE.md`'ye göre inceler; bulgular düzeltilir | Bulgu listesi ve kapanışları | bekliyor |
| D10 | Teslim | README (kurulum, mimari özeti, yapılamayanlar: eval sonuç tablosu yapılmadı, yerine `make smoke` var), `make e2e`, `ai-sessions/` | e2e: compose up → brief → `completed`, tekrar gönderim yok | bekliyor |

**D1 notu:** D2'nin compile sonucunu karşılaştıracağı referans SQL `backend/internal/seed/seedtest` içindeki `SampleBriefAudienceSQL` (D2'de oraya taşındı); seed çıktısı `goldenFingerprint` ile sabit, (eval yapılmadı, seed'e bağlı eval fixture'ı yok); `ANTHROPIC_API_KEY` artık hiçbir container'a gitmiyor, D3'te `api`'ye açıkça eklenmeli; yerel shell'de `NODE_ENV=production` olduğundan npm komutları `--include=dev` ister. D2'ye geçilebilir: evet.

**D5 notu:** Bilinmeyen şehir count endpoint'inde 200 ve 0 kişi döner (#54); bu D5'te ele alınacak.

**D4 notu:** Base: bfd8db77d797067864252b530d806a3aefcd8bff. Sözleşme `frontend-flow` dalındaki `docs/api-contract.md` (#66). `frontend/nginx.conf`'taki SSE yorumu ve `proxy_buffering off` artık gereksiz; frontend dalına bırakıldı. Testleri kullanıcının isteğiyle ana oturum yazdı, test-writer ve mutasyon denemesi yok; bu dilim #52'nin istisnasıdır (reviewer, minor: #52'ye yazılmadı). `scripts/smoke.sh` `jq` yoksa bunu söylemez, "answer does not match the contract" der (reviewer, minor; açık). Modele kitle kuralı gönderilmez, yalnız brief gider. İçerik prompt'u bir kez sıkılaştırıldı (`content-v2`); gerçek API'de tek denemede tam tutmadı: şehir, "fark ettik" ve uydurma stok gitti, ama metinde "alışverişinizi tamamlamak" ve "tekrar aramızda görmek" kaldı (açık; validator bunu göremez, #62).
