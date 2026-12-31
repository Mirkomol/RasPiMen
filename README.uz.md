<p align="center"><img src="web/public/icon.svg" width="88" alt=""></p>
<h1 align="center">RasPiMen</h1>
<p align="center">Raspberry Pi uchun tez va universal web boshqaruv paneli.<br><a href="README.md">English</a></p>

![Jonli grafiklar bilan umumiy sahifa](docs/overview.png)

Pi ichida nimalar ishlayotganini istalgan telefon, planshet yoki kompyuterdan körasiz va boshqarasiz. RasPiMen – taxminan 15 MB xotira ishlatadigan bitta 10 MB dastur. Maʼlumotlar bazasi yöq, körsatkichlar xotirada saqlanadi, shuning uchun SD karta ortiqcha eskirmaydi.

## Imkoniyatlari

- **Umumiy** – protsessor, xotira, harorat, ventilyator, tarmoq va disk grafiklari, quvvat haqida ogohlantirishlar
- **Ilovalar** – Pi-hole, Jellyfin, Nextcloud, Immich, Home Assistant va boshqalarni bir bosishda örnatish
- **Boshqaruv botlari** – bitta konteyner uchun alohida Telegram bot, uni paneldan foydalanmaydigan odamga ham bersa böladi: holat oddiy tilda, töxtasa yoki xato beraversa ehtimoliy sababi bilan ogohlantirish va qayta ishga tushirish tugmasi
- **Botlar** – kod yozmasdan Telegram bot yaratish (tugmali javoblar yoki mijozlarga bot orqali javob berish) yoki Python, Node.js, Docker’dagi öz botingizni ishga tushirish
- **Loyihalar** – öz botlaringiz va saytlaringizni Git havolasi, papka yoki Compose fayli orqali ishga tushirish; qölda ishga tushirganlaringiz ham körinadi
- **Docker** – konteynerlar, obrazlar va jonli loglar
- **Servislar va jarayonlar** – ishga tushirish, töxtatish, avto-ishga tushish, jurnal, qotgan jarayonni tugatish
- **Fayllar** – sudrab tashlab yuklash, fayl yoki butun papkani yuklab olish, matnni tahrirlash
- **Terminal** – brauzerda töliq terminal
- **GPIO** – 40 pinli ulagichning har bir pinini körish va boshqarish
- **Tarmoq** – Wi-Fi, manzillar va Tailscale orqali bir bosishda HTTPS
- **Yangilanishlar** – tizim yangilanishlarini körish va örnatish
- **Telegram bot** – konteyner yoki servis töxtasa, Docker ishlamay qolsa, disk tölsa, Pi qizib ketsa yoki öchib yonsa xabar beradi, har kuni hisobot yuboradi va telefoningizda tugmali boshqaruv paneli böladi: holat, grafik rasmlar, konteynerlar, ishdan chiqqan servislar, jarayonlar, tarmoq, yangilanishlar va Pi’ni qayta yoqish. Pi’dagi Claude Code akkauntlarini ham kuzatadi: akkauntdan chiqib ketilsa yoki kirish muddati tugayotgan bölsa ogohlantiradi, qayta kirishni esa shu chatning özida bajarasiz

## Örnatish

Raspberry Pi OS yoki Debian örnatilgan Raspberry Pi kerak. Dastur 64-bit Debian 13 li Pi 5’da ishlab chiqilgan. Eski modellar uchun 32-bit versiya ham bor, lekin u haqiqiy qurilmada sinalmagan. Ilovalar va Docker sahifalari uchun [Docker](https://docs.docker.com/engine/install/debian/) 25 yoki yangirogʻi kerak.

```sh
curl -fsSL https://raw.githubusercontent.com/Mirkomol/RasPiMen/main/scripts/install.sh | sudo sh
```

Chiqqan manzilni oching (masalan, `http://raspberrypi.local:8088`) va bir martalik kodni kiritib, parol yarating. Yangilash uchun shu buyruqni qayta bajaring.

### Istalgan joydan ulanish

Pi’ga va telefon yoki kompyuteringizga [Tailscale](https://tailscale.com/download) örnating. Keyin **Tarmoq → Tailscale orqali HTTPS** bölimida **Yoqish** tugmasini bosing. Routerda port ochmasdan, haqiqiy sertifikatli shaxsiy manzil olasiz. HTTPS orqali RasPiMen’ni telefon ekraniga ilova sifatida ham qöshish mumkin.

### Buyruqlar

```sh
sudo raspimen setup-code       # bir martalik kodni qayta körsatish
sudo raspimen reset-password   # parol unutilgan bölsa
journalctl -u raspimen         # loglar, har bir özgarish yoziladi
```

Olib tashlash uchun `sudo systemctl disable --now raspimen` buyrugʻini bajaring, keyin `/usr/local/bin/raspimen` va `/etc/systemd/system/raspimen.service` fayllarini öchiring. Sozlamalar va ilovalar maʼlumotlari `/var/lib/raspimen` papkasida qoladi.

## Mac ilovasi

macOS 13 va undan yangi versiyalar uchun ilova. Uni ochsangiz, mavjud SSH sozlamalaringiz va kalitlaringiz bilan Pi’ga ulanadi va panelga parolsiz kiradi. Pi’da panel hali yöq bölsa, uni örnatishni taklif qiladi. Aloqa uzilsa, özi qayta ulanadi.

Uni Go, Node.js va Xcode Command Line Tools bor Mac’da yigʻing:

```sh
make mac    # release/RasPiMen.app
```

Ilova Apple tomonidan tasdiqlanmagan (notarized emas). Boshqa joydan yuklab olingan nusxani macOS bloklaydi, unga System Settings → Privacy & Security bölimida ruxsat berish kerak.

## Xavfsizlik

RasPiMen butun tizimni boshqaradi va root sifatida ishlaydi. **Parolni bilgan odam Pi ustidan töliq nazoratga ega böladi.**

- 8088 portni internetga ochmang. Tashqaridan ulanish uchun Tailscale ishlating.
- Uy tarmogʻidagi oddiy HTTP shifrlanmaydi. Ishonchsiz tarmoqda Tailscale HTTPS manzilidan foydalaning.
- Telegram bot ixtiyoriy va faqat uni ulagan odamga javob beradi. U konteynerlarni yoqadi, töxtatadi va qayta ishga tushiradi, ishdan chiqqan servisni qayta ishga tushiradi, yangilanishlarni örnatadi, Claude Code akkauntiga qayta kiradi va Pi’ni qayta yoqadi; biror narsani uzadigan har bir amal oldin sörab olinadi. Boshqaruv boti esa faqat öz konteynerini yoqadi va qayta ishga tushiradi va faqat egasi taklif qilgan odamlarga javob beradi. Xabarlar, jumladan siz söragan loglar, Telegram orqali ötadi, shuning uchun Telegram akkauntingizga kirgan odam ularni öqiy oladi.
- Siz qöshgan loyiha Docker’dan Pi’dagi istalgan faylga ruxsat sörashi mumkin. Faqat ishonchli loyihalarni qöshing.

## Litsenziya

[MIT](LICENSE). RasPiMen mustaqil loyiha, Raspberry Pi Ltd bilan bogʻliq emas.
