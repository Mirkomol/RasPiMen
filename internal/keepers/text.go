package keepers

import "regexp"

// Programs often write the time themselves; the bot shows it already.
var stampPattern = regexp.MustCompile(`^\[?\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:?\d\d)?\]?\s*`)

// Every text as {Uzbek, English}. In Uzbek the letter o' is always written as ö.
// The readers may never have seen the panel, so nothing here is technical.
var texts = map[string][2]string{
	"cmd_start": {"Holat va boshqaruv", "State and control"},
	"hello": {
		"Bu bot shu dastur ishlayotganini kuzatadi. Dastur töxtasa yoki xato bera boshlasa, özim yozaman.\n\nPastdagi 🏠 Holat tugmasi hozirgi ahvolni körsatadi. Dastur javob bermay qolsa, 🔄 tugmasini bosing.",
		"This bot watches whether the program works. If it stops or starts to fail, I will write to you.\n\nThe 🏠 State button below shows how it is doing. If the program does not answer, press 🔄.",
	},
	"not_paired": {
		"🔑 Men sizni hali tanimayman.\n\nRasPiMen’ni oching: Botlar → shu botning kartasi → «Ochish». Telegram ochilgach, pastdagi «Start»ni yana bir marta bosing.",
		"🔑 I do not know you yet.\n\nOpen RasPiMen: Bots → the card of this bot → Open. When Telegram opens, press Start at the bottom once more.",
	},
	"stranger": {
		"🔒 Bu yopiq bot. Kirish uchun bot egasidan taklif havolasini sörang va ösha havola orqali oching.",
		"🔒 This bot is private. Ask its owner for an invitation link and open the bot with it.",
	},
	"joined": {"👤 %s botga qöshildi.", "👤 %s joined the bot."},

	"btn_home":     {"🏠 Holat", "🏠 State"},
	"btn_refresh":  {"🔃 Yangilash", "🔃 Refresh"},
	"btn_restart":  {"🔄 Qayta ishga tushirish", "🔄 Restart"},
	"btn_stop":     {"⏸ Töxtatib turish", "⏸ Pause"},
	"btn_start":    {"▶️ Ishga tushirish", "▶️ Start"},
	"btn_errors":   {"⚠️ Xatolar", "⚠️ Errors"},
	"btn_logs":     {"📄 Log", "📄 Log"},
	"btn_auto_on":  {"🛟 Özi tuzatsin: yoniq", "🛟 Repair by itself: on"},
	"btn_auto_off": {"🛟 Özi tuzatsin: öchiq", "🛟 Repair by itself: off"},
	"btn_people":   {"👥 Kimlar boshqara oladi", "👥 Who can control it"},
	"btn_invite":   {"➕ Odam qöshish", "➕ Add a person"},
	"btn_share":    {"📨 Havolani yuborish", "📨 Send the link"},
	"btn_back":     {"← Orqaga", "← Back"},
	"btn_yes":      {"✅ Ha", "✅ Yes"},
	"btn_no":       {"Yöq", "No"},

	"state_good":    {"🟢 Ishlayapti", "🟢 It works"},
	"state_failing": {"🟡 Yoniq, lekin xato beryapti", "🟡 It is on, but it reports errors"},
	"state_down":    {"🔴 Ishlamayapti", "🔴 It does not work"},
	"state_paused":  {"⏸ Töxtatib qöyilgan", "⏸ Paused"},
	"since":         {"⏱ Yoniq: %s", "⏱ On for %s"},
	"last_day":      {"Oxirgi 24 soat (har katak 2 soat, öng tomoni hozir):", "Last 24 hours (2 hours each, now is on the right):"},
	"legend":        {"🟩 ishlagan  🟥 xato bölgan  ⬜️ jim turgan", "🟩 worked  🟥 had errors  ⬜️ silent"},
	"errors":        {"⚠️ Xatolar: %d ta", "⚠️ Errors: %d"},
	"last_line":     {"📝 Oxirgi yozuvdan beri: %s", "📝 Last entry: %s ago"},

	"sure_restart":  {"Dastur qayta ishga tushirilsinmi? U taxminan yarim daqiqa ishlamay turadi.", "Restart the program? It will be off for about half a minute."},
	"sure_stop":     {"Dastur töxtatib turilsinmi? Özingiz ▶️ tugmasini bosmaguningizcha ishlamaydi.", "Pause the program? It stays off until you press ▶️."},
	"working":       {"Bajarilmoqda…", "Working…"},
	"wait":          {"⏳ Bajarilmoqda…", "⏳ Working…"},
	"wait_text":     {"Bir necha soniya kuting.", "This takes a few seconds."},
	"done_restart":  {"✅ Qayta ishga tushirildi.", "✅ Restarted."},
	"done_stop":     {"⏸ Töxtatildi.", "⏸ Paused."},
	"done_start":    {"✅ Ishga tushirildi.", "✅ Started."},
	"failed_action": {"🔴 Bajarib bölmadi", "🔴 It did not work"},

	"someone_restart": {"🔄 %s dasturni qayta ishga tushirdi.", "🔄 %s restarted the program."},
	"someone_stop":    {"⏸ %s dasturni töxtatib qöydi.", "⏸ %s paused the program."},
	"someone_start":   {"▶️ %s dasturni ishga tushirdi.", "▶️ %s started the program."},

	"warn_stopped":      {"🔴 Dastur töxtab qoldi", "🔴 The program has stopped"},
	"warn_stopped_text": {"Yana ishlashi uchun tugmani bosing:", "Press the button to start it again:"},
	"warn_works":        {"🟢 Dastur yana ishlayapti", "🟢 The program works again"},
	"warn_gone":         {"🔴 Dastur topilmayapti", "🔴 The program was not found"},
	"warn_gone_text":    {"Konteyner Pi’da yöq. Uni yangilayotgan bölsangiz, biroz kuting.", "The container is not on the Pi. If you are updating it, wait a little."},
	"warn_failing":      {"🟡 Dastur yoniq, lekin xato beryapti", "🟡 The program is on, but it keeps failing"},
	"no_docker":         {"Docker javob bermayapti.", "Docker does not answer."},

	"auto_on":             {"🛟 Yoqildi: dastur töxtasa yoki aloqasi uzilsa, uni özim qayta ishga tushiraman va sizga yozaman.", "🛟 On: if the program stops or loses its connection, I restart it and tell you."},
	"auto_off":            {"🛟 Öchirildi: faqat ogohlantiraman, qayta ishga tushirishni özingiz bosasiz.", "🛟 Off: I only warn you, and you press restart yourself."},
	"auto_started":        {"🛟 Dastur töxtagan edi, qayta yoqdim", "🛟 The program had stopped, so I started it"},
	"auto_started_text":   {"Hech narsa qilishingiz shart emas.", "You do not have to do anything."},
	"auto_restarted":      {"🛟 Dastur xato berayotgan edi, qayta ishga tushirdim", "🛟 The program kept failing, so I restarted it"},
	"auto_restarted_text": {"Xato takrorlansa, yana yozaman.", "I will write again if the errors come back."},

	"why_login":   {"Dastur hisobdan chiqib qolgan. Qayta ishga tushirish yordam bermaydi, hisobga qaytadan kirish kerak.", "The program was signed out. A restart does not help; somebody has to sign in again."},
	"why_ai":      {"Sunʼiy intellekt xizmati javob bermagan. Köpincha limit tugagan yoki hisobdan chiqib ketgan böladi. Qayta ishga tushirish yordam bermasligi mumkin: limit yangilanishini kuting yoki hisobni tekshiring.", "The AI service did not answer. Usually its limit is used up or the account was signed out. A restart may not help: wait for the limit to reset or check the account."},
	"why_flood":   {"Juda köp sörov yuborilgan, xizmat vaqtincha cheklagan. Biroz kuting, özi ötib ketadi.", "Too many requests were sent, and the service set a limit for a while. Wait; it passes by itself."},
	"why_disk":    {"Pi’da joy tugagan. Diskni böshatish kerak.", "The Pi has no free space. Some files have to be deleted."},
	"why_memory":  {"Dasturga xotira yetmagan. Qayta ishga tushirib köring.", "The program ran out of memory. Try a restart."},
	"why_network": {"Internet yoki xizmat bilan aloqa uzilgan. Qayta ishga tushirish odatda yordam beradi.", "The connection to the internet or a service was lost. A restart usually helps."},
	"why_unknown": {"Sababi aniq emas. Qayta ishga tushirib köring, takrorlansa «Xatolar»ni oching.", "The reason is not clear. Try a restart; if it happens again, open Errors."},

	"errors_title": {"⚠️ 24 soatdagi xatolar: %d ta", "⚠️ Errors in 24 hours: %d"},
	"no_errors":    {"✅ Xato bölmagan.", "✅ There were no errors."},
	"log_empty":    {"24 soat ichida hech narsa yozilmagan.", "Nothing was written in 24 hours."},

	"people":      {"Bu botni boshqara oladiganlar:", "These people can control this bot:"},
	"only_first":  {"Odam qöshish faqat botni ulagan kishiga mumkin.", "Only the person who connected the bot can add people."},
	"full":        {"Odamlar soni chegaraga yetgan.", "There is no room for more people."},
	"invite":      {"Bu havolani kerakli odamga yuboring. U ochib «Start»ni bosadi. Havola bir kishiga va 24 soatga yaraydi.", "Send this link to the person. They open it and press Start. It works for one person and for 24 hours."},
	"invite_text": {"%s dasturini shu bot orqali kuzatish va boshqarish mumkin", "Watch and control %s with this bot"},
}

func text(lang, key string) string {
	if lang == "en" {
		return texts[key][1]
	}
	return texts[key][0]
}
