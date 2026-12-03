# Tasarım yönü

Panelin görünüşü Insider One'ın herkese açık sitesinden okunan değerlere dayanır. Değerler 3 Aralık 2026'da Playwright ile hesaplanmış stillerden (`getComputedStyle`) alındı.

## Kaynaklar

- Ana sayfa: https://insiderone.com/
- Platform: https://insiderone.com/platform/
- CDP ürün sayfası: https://insiderone.com/customer-data-management/
- SMS sayfası: https://insiderone.com/sms-marketing/ (eski marka görünümü; renkleri alınmadı)

## Gözlenenler

| Konu | Sitede | Panelde |
|---|---|---|
| Tema | Krem zemin, koyu mürdüm/siyah bölümler | Açık tema: krem çalışma alanı, koyu mürdüm sol menü |
| Vurgu | `#F4482B`; düğmede `#E92E2F` → `#FF6126` geçişi | Vurgu grafikte aynı, düğmede beyaz yazı için koyu tonu (5,4:1) |
| Olumlu | Koyu zeminde nane `#50E9C3` | Menüde aynı, açık zeminde koyu tonu |
| Yazı | Başlık Red Hat Display 400, gövde Figtree 400/500 | Tek aile: Albert Sans; başlık 500/600, gövde 400 |
| Köşe | Kart 16–24, düğme 80, küçük öğe 6 | Kart 16, küçük öğe 8, düğme tam yuvarlak |
| Boşluk | Kart içi 24, kart arası 32 | Kart içi 24, kart arası 24, adım 4/8 |
| Kart | Kremden açık yüzey, 1–2 piksellik mürdüm halka, çok hafif gölge | Aynı |

## Token'lar

```css
--brand-canvas: #efebe4;   /* zemin */
--brand-surface: #fbf9f6;  /* kart */
--brand-ink: #261a28;      /* metin ve sol menü */
--brand-muted: #635965;    /* ikincil metin, zeminde 5,6:1 */
--brand-accent: #f4482b;   /* vurgu ve çubuk; metinde kullanılmaz */
--brand-action: #c9301a;   /* düğme ve bağlantı; beyaz yazıyla 5,4:1 */
--brand-positive: #0b6b57; /* tamam */
--brand-mint: #50e9c3;     /* koyu zeminde tamam */
--brand-line: rgb(38 26 40 / 10%); /* halka ve ayraç */
--brand-radius: 16px;      /* kart köşesi */
```

Hata (`#a3123a`) ve uyarı (`#7a4b00`) renkleri markadan değil, anlam için eklendi; hata, vurgu kırmızısıyla karışmasın diye daha mor bir kırmızıdır ve her zaman metinle birlikte görünür.

## Skill'ler ve bileşenler

- Düzen, boşluk, bileşen kalitesi: [apple-design](https://github.com/dickwu/apple-design-skill)
- Erişilebilirlik ve bileşen kuralları (tasarım sistemi üreteci bu ekran için çalıştırıldı): [ui-ux-pro-max](https://github.com/nextlevelbuilder/ui-ux-pro-max-skill). Önerdiği mavi palet ve Fira yazıları alınmadı.
- Bileşenler: [shadcn-vue](https://www.shadcn-vue.com/) (button, card, badge, progress), altında [Reka UI](https://reka-ui.com/) ve [Tailwind CSS v4](https://tailwindcss.com/). Çekmece menü ve bildirim aynı token'larla elle yazıldı.

Çakışmada öncelik: marka token'ları, sonra skill'lerin düzeni; shadcn-vue sadece yapı taşı verir.

## Karar: Tailwind CSS ve shadcn-vue

Bu dalda `DECISIONS.md`'ye yazılmadı; numarası ana dalda birleştirince verilir.

- **Karar:** Bileşenler shadcn-vue ile (`reka-nova` stili, Reka UI üstünde) projeye kopyalanır, stil Tailwind CSS v4 ve marka token'larıyla verilir. Sürümler sabittir. CLI'ın eklediği Google Fonts isteği, `tw-animate-css` ve gevşek sürüm aralıkları geri alınır.
- **Alternatif:** Aynı token'larla düz CSS ve elle yazılmış bileşenler; hazır görünümlü bir Vue bileşen kütüphanesi (Vuetify, PrimeVue).
- **Neden:** Kod bizde durur, test id'leri ve roller kendi DOM'umuzda kalır, klavye ve ekran okuyucu davranışı Reka UI'dan gelir. Hazır görünümlü kütüphane marka token'larıyla çakışırdı. Bedeli: kopyalanan dosyalar proje stilinde değildir (çift tırnak, noktalı virgül yok) ve `cn`, `reka-ui`, `class-variance-authority` bağımlılıkları gelir. Her `add` sonrasında `style.css` ve `package.json` farkı elle kontrol edilir.

## İkonlar ve durumlar

Tek koleksiyon Phosphor (`ph`, MIT), normal kalınlık. SVG dosyaları better-icons CLI ile alınır, `frontend/src/icons/` altında durur ve derlemede satır içine girer; ikon paketi yoktur. Boyut ölçeği 16, 20 ve 32 px (`--icon-sm`, `--icon-md`, `--icon-lg`).

| Durum | İkon | Renk token'ı |
| --- | --- | --- |
| Tamamlanan | `check-circle-fill` | `--status-done` |
| Aktif | `circle-fill` (adımlarda numarayla) | `--status-active` |
| Bekleyen | `circle` | `--status-waiting` |
| Kilitli | `lock` | `--status-locked` |
| Başarısız | `x-circle-fill` | `--status-failed` |

Token'lar koyu yüzeyde (`.on-dark`: menü ve bildirim) açık değerini alır. Durum ikonu yalnızca `StatusIcon` ile çizilir.

## Bilerek almadıklarımız

- Logo, görsel, ikon ve metinler.
- Yazı dosyaları. Yerine benzer hissi veren, açık lisanslı (OFL) [Albert Sans](https://fontsource.org/fonts/albert-sans); Türkçe harfler için `latin-ext` içerir ve paketten gelir, dış istek yapmaz.
- Pazarlama dili: tam ekran görseller, geçişli başlıklar, cam efekti, dev köşe kıvrımları.
