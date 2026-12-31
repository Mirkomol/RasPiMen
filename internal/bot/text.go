package bot

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Mirkomol/RasPiMen/internal/docker"
	"github.com/Mirkomol/RasPiMen/internal/telegram"
)

// Every text as {Uzbek, English}. In Uzbek the letter o' is always written as ö.
var texts = map[string][2]string{
	"cmd_status":   {"📊 Holat", "📊 Status"},
	"cmd_chart":    {"📈 Grafik", "📈 Chart"},
	"cmd_docker":   {"🐳 Docker", "🐳 Docker"},
	"cmd_services": {"⚙️ Servislar", "⚙️ Services"},
	"cmd_settings": {"🔔 Sozlamalar", "🔔 Settings"},
	"hello": {
		"✅ Bot ulandi.\n\nKonteyner yoki servis töxtasa, Docker ishlamay qolsa, disk yoki xotira tölsa, Pi qizib ketsa yoki öchib yonsa, shu yerga xabar keladi. Har kuni qisqa hisobot ham yuboraman.\n\nBoshqarish uchun pastdagi 📊 Holat tugmasini bosing, qolgan hamma narsa öshha yerdagi tugmalarda.",
		"✅ The bot is connected.\n\nYou will get a message here when a container or service stops, Docker fails, the disk or memory fills up, the Pi overheats or it restarts. There is also a short daily report.\n\nPress 📊 Status below; everything else is behind the buttons there.",
	},
	"help": {
		"Pastdagi tugmalardan foydalaning:\n📊 Holat – hammasi bir joyda\n📈 Grafik – protsessor, xotira va harorat rasmda\n🐳 Docker – konteynerlarni boshqarish\n⚙️ Servislar – ishdan chiqqan servislar\n\n/settings – hisobot vaqti, jim rejim va til",
		"Use the buttons below:\n📊 Status – everything in one place\n📈 Chart – CPU, memory and temperature as a picture\n🐳 Docker – control containers\n⚙️ Services – failed services\n\n/settings – report time, quiet mode and language",
	},
	"booted": {"🔌 Pi yondi va ishlayapti.", "🔌 The Pi has started and is running."},

	"btn_refresh":    {"🔃 Yangilash", "🔃 Refresh"},
	"btn_home":       {"🏠 Bosh sahifa", "🏠 Home"},
	"btn_top":        {"🔥 Jarayonlar", "🔥 Processes"},
	"btn_disk":       {"💾 Disk", "💾 Disk"},
	"btn_net":        {"🌐 Tarmoq", "🌐 Network"},
	"btn_updates":    {"⬆️ Yangilanishlar", "⬆️ Updates"},
	"btn_reboot":     {"🔌 Pi’ni qayta yoqish", "🔌 Restart the Pi"},
	"btn_restart":    {"🔄 Qayta ishga tushirish", "🔄 Restart"},
	"btn_stop":       {"⏸ Töxtatish", "⏸ Stop"},
	"btn_start":      {"▶️ Ishga tushirish", "▶️ Start"},
	"btn_logs":       {"📄 Log", "📄 Log"},
	"btn_back":       {"← Konteynerlar", "← Containers"},
	"btn_yes":        {"✅ Ha", "✅ Yes"},
	"btn_no":         {"Yöq", "No"},
	"btn_hour":       {"1 soat", "1 hour"},
	"btn_day":        {"24 soat", "24 hours"},
	"btn_close":      {"✖️ Yopish", "✖️ Close"},
	"btn_upgrade":    {"⬆️ Hozir örnatish", "⬆️ Install now"},
	"btn_report_off": {"Hisobot kerak emas", "No daily report"},
	"btn_mute_1":     {"🔕 1 soat jim", "🔕 Quiet for 1 h"},
	"btn_mute_8":     {"🔕 8 soat jim", "🔕 Quiet for 8 h"},
	"btn_unmute":     {"🔔 Ogohlantirishlarni yoqish", "🔔 Turn warnings on"},

	"cmd_claude":       {"🤖 Claude", "🤖 Claude"},
	"btn_login":        {"🔑 Qayta kirish", "🔑 Sign in again"},
	"btn_open_claude":  {"🌐 Kirish sahifasini ochish", "🌐 Open the sign-in page"},
	"btn_cancel":       {"Bekor qilish", "Cancel"},
	"btn_back_claude":  {"← Claude", "← Claude"},
	"claude_user":      {"Pi’dagi Claude (%s)", "Claude on the Pi (%s)"},
	"claude_container": {"Konteyner: %s", "Container: %s"},
	"claude_in":        {"Akkauntga kirilgan.", "Signed in."},
	"claude_out":       {"Akkauntdan chiqib ketgan.", "Signed out."},
	"claude_ends":      {"Kirish muddati %s ichida tugaydi.", "The sign-in ends in %s."},
	"claude_until":     {"Muddati: %s", "Valid until: %s"},
	"claude_unknown":   {"Holatini bilib bölmadi.", "Could not read the state."},
	"claude_none":      {"Claude Code topilmadi.", "Claude Code was not found."},
	"claude_steps": {
		"1. Pastdagi tugma bilan sahifani oching va ruxsat bering.\n2. Chiqqan kodni nusxalang.\n3. Kodni shu yerga xabar qilib yuboring. 10 daqiqa vaqtingiz bor.",
		"1. Open the page with the button below and allow access.\n2. Copy the code it shows.\n3. Send the code here as a message. You have 10 minutes.",
	},
	"claude_use":    {"Shu akkaunt bilan kiring: %s", "Sign in with this account: %s"},
	"claude_late":   {"Bu kodning vaqti ötgan. «Qayta kirish»ni yana bosing.", "This code is too late. Press Sign in again."},
	"claude_failed": {"Kod qabul qilinmadi. Qaytadan urinib köring.", "The code was not accepted. Please try again."},
	"claude_done":   {"✅ Kirildi.", "✅ Signed in."},
	"claude_other":  {"⚠️ Boshqa akkaunt bilan kirildi. Avval %s edi.", "⚠️ Another account was used. Before it was %s."},

	"choose":        {"Konteynerni tanlang:", "Choose a container:"},
	"gone":          {"Bu konteyner endi yöq yoki qayta yaratilgan.", "This container no longer exists or was created again."},
	"sure":          {"Qayta ishga tushirilsinmi? U bir necha soniya ishlamay turadi.", "Restart it? It will be unavailable for a few seconds."},
	"sure_stop":     {"Töxtatilsinmi? Özingiz qayta ishga tushirmaguningizcha ishlamaydi.", "Stop it? It stays off until you start it again."},
	"sure_service":  {"Bu servis qayta ishga tushirilsinmi?", "Restart this service?"},
	"sure_reboot":   {"Pi qayta yoqilsinmi? Hamma narsa 1–2 daqiqa ishlamaydi. Yonganida xabar yuboraman.", "Restart the Pi? Everything will be unavailable for 1–2 minutes. I will write when it is back."},
	"sure_upgrade":  {"Örnatish bir necha daqiqa davom etadi, baʼzi dasturlar qisqa uzilishi mumkin.", "Installing takes a few minutes, and some programs may be interrupted briefly."},
	"rebooting":     {"🔌 Pi qayta yonmoqda. Tayyor bölganida yozaman.", "🔌 The Pi is restarting. I will write when it is ready."},
	"expired":       {"Bu tugmaning vaqti ötgan. Qaytadan bosing.", "This button has expired. Please start again."},
	"busy":          {"⏳ Hozir boshqa amal bajarilmoqda. U tugagach qayta urining.", "⏳ Another operation is running. Try again when it has finished."},
	"working":       {"Bajarilmoqda…", "Working…"},
	"done_restart":  {"✅ Qayta ishga tushirildi.", "✅ Restarted."},
	"done_stop":     {"⏸ Töxtatildi.", "⏸ Stopped."},
	"done_start":    {"▶️ Ishga tushirildi.", "▶️ Started."},
	"failed_action": {"🔴 Bajarib bölmadi:", "🔴 It did not work:"},
	"log_empty":     {"Log bösh.", "The log is empty."},
	"usage":         {"Protsessor: %.1f%%", "CPU: %.1f%%"},
	"usage_memory":  {"Xotira: %.0f MB", "Memory: %.0f MB"},

	"top_cpu":          {"Protsessorni eng köp band qilganlar:", "Most CPU:"},
	"top_memory":       {"Xotirani eng köp band qilganlar:", "Most memory:"},
	"net_cable":        {"Kabel", "Cable"},
	"net_no_tailscale": {"Tailscale ulanmagan", "Tailscale is not connected"},
	"net_speed":        {"⬇️ %s   ⬆️ %s", "⬇️ %s   ⬆️ %s"},
	"no_updates":       {"✅ Hamma dasturlar yangi.", "✅ Everything is up to date."},
	"updates_ready":    {"%d ta yangilanish bor, shundan %d tasi xavfsizlik uchun.", "%d updates are available, %d of them for security."},
	"more":             {"… va yana %d ta", "… and %d more"},
	"checked":          {"Tekshirilganiga: %s", "Last checked: %s ago"},
	"upgrade_started":  {"⏳ Örnatish boshlandi. Tugagach yozaman.", "⏳ Installing. I will write when it is done."},
	"upgrade_done":     {"✅ Yangilanishlar örnatildi.", "✅ The updates are installed."},
	"upgrade_failed":   {"Yangilanishlarni örnatib bölmadi:", "Could not install the updates:"},

	"chart_cpu":    {"Protsessor", "CPU"},
	"chart_memory": {"Xotira", "Memory"},
	"chart_temp":   {"Harorat", "Temperature"},
	"chart_peak":   {"eng yuqori: %s", "highest: %s"},
	"chart_hour":   {"📈 Oxirgi 1 soat", "📈 Last hour"},
	"chart_day":    {"📈 Oxirgi 24 soat", "📈 Last 24 hours"},
	"chart_empty":  {"Grafik uchun maʼlumot hali yigʻilmagan. Bir daqiqadan keyin urinib köring.", "There is not enough data for a chart yet. Try again in a minute."},

	"report_at":     {"☀️ Kunlik hisobot: %s", "☀️ Daily report: %s"},
	"report_off":    {"☀️ Kunlik hisobot: öchirilgan", "☀️ Daily report: off"},
	"muted":         {"🔕 Ogohlantirishlar yana %s kelmaydi", "🔕 No warnings for another %s"},
	"unmuted":       {"🔔 Ogohlantirishlar yoniq", "🔔 Warnings are on"},
	"settings_help": {"Özgartirish uchun tugmani bosing:", "Press a button to change it:"},

	"report":        {"☀️ Kunlik hisobot", "☀️ Daily report"},
	"max_temp":      {"🌡 24 soatdagi eng yuqori harorat: %.0f °C", "🌡 Highest temperature in 24 hours: %.0f °C"},
	"reboot_needed": {"🟡 Yangilanishlar kuchga kirishi uchun Pi’ni qayta yoqing.", "🟡 Restart the Pi to finish installing updates."},
	"fine":          {"✅ Hammasi joyida.", "✅ Everything is fine."},

	"docker_down":       {"Docker ishlamayapti. Konteynerlar ham töxtagan bölishi mumkin.", "Docker is not working. The containers may have stopped too."},
	"docker_down_ok":    {"Docker yana ishlayapti.", "Docker is working again."},
	"container_down":    {"Konteyner ishlamayapti: %s\n%s", "Container is not working: %s\n%s"},
	"container_down_ok": {"Konteyner yana ishlayapti: %s", "Container is working again: %s"},
	"service_failed":    {"Servis ishdan chiqdi: %s", "Service failed: %s"},
	"service_failed_ok": {"Servisdagi nosozlik tugadi: %s", "Service is no longer failed: %s"},
	"disk_full":         {"Disk tölmoqda: %s, %.0f%% band", "Disk is filling up: %s, %.0f%% used"},
	"disk_full_ok":      {"Diskda joy böshadi: %s", "Disk has free space again: %s"},
	"hot":               {"Pi qizib ketdi: %.0f °C", "The Pi is too hot: %.0f °C"},
	"hot_ok":            {"Pi soviydi.", "The Pi has cooled down."},
	"memory_full":       {"Xotira deyarli tugadi: %.0f%% band", "Memory is almost full: %.0f%% used"},
	"memory_full_ok":    {"Xotira böshadi.", "Memory is available again."},
	"under_voltage":     {"Pi’ga quvvat yetmayapti. Quvvat blokini va kabelni tekshiring.", "The Pi is not getting enough power. Check the power supply and cable."},
	"under_voltage_ok":  {"Quvvat yana yetarli.", "The power is sufficient again."},

	"uptime":    {"⏱ Yoniq: %s", "⏱ Uptime: %s"},
	"cpu":       {"%s %.0f%% · Protsessor", "%s %.0f%% · CPU"},
	"memory":    {"%s %.0f%% · Xotira (%.1f / %.1f GB)", "%s %.0f%% · Memory (%.1f / %.1f GB)"},
	"temp":      {"🌡 Harorat: %.0f °C", "🌡 Temperature: %.0f °C"},
	"disk":      {"%s %.0f%% · Disk %s (%.0f GB bösh)", "%s %.0f%% · Disk %s (%.0f GB free)"},
	"running":   {"🐳 Konteynerlar: %d tadan %d tasi ishlayapti", "🐳 Containers: %[2]d of %[1]d running"},
	"none":      {"Konteynerlar yöq.", "There are no containers."},
	"no_docker": {"Docker örnatilmagan yoki ishlamayapti.", "Docker is not installed or not running."},
	"no_list":   {"Servislar röyxatini olib bölmadi.", "Could not read the list of services."},
	"all_good":  {"✅ Ishdan chiqqan servis yöq.", "✅ No service has failed."},
	"failed":    {"🔴 Ishdan chiqqan servislar:", "🔴 Failed services:"},
}

func text(lang, key string) string {
	if lang == "en" {
		return texts[key][1]
	}
	return texts[key][0]
}

const gb = 1 << 30

// bar shows a share as ten blocks; anything above zero gets at least one.
func bar(percent float64) string {
	full := int(math.Round(percent / 10))
	if percent >= 1 {
		full = max(full, 1)
	}
	full = min(max(full, 0), 10)
	return strings.Repeat("▰", full) + strings.Repeat("▱", 10-full)
}

func (s Snapshot) status(lang string) string {
	var lines []string
	add := func(key string, args ...any) { lines = append(lines, fmt.Sprintf(text(lang, key), args...)) }
	if m := s.Sample; m != nil {
		used := share(m.MemUsed, m.MemTotal)
		add("cpu", bar(m.CPU), m.CPU)
		add("memory", bar(used), used, float64(m.MemUsed)/gb, float64(m.MemTotal)/gb)
	}
	lines = append(lines, s.disks(lang), "")
	if m := s.Sample; m != nil && m.Temp != nil {
		add("temp", *m.Temp)
	}
	if s.DockerErr != nil {
		add("no_docker")
	} else {
		running := 0
		for _, c := range s.Containers {
			if c.Healthy() {
				running++
			}
		}
		add("running", len(s.Containers), running)
	}
	add("uptime", telegram.Span(lang, time.Duration(s.Info.UptimeSeconds)*time.Second))
	return strings.Join(lines, "\n")
}

func (s Snapshot) disks(lang string) string {
	var lines []string
	for _, d := range s.Info.Disks {
		if !strings.HasPrefix(d.Mount, "/boot") {
			used := share(d.Used, d.Total)
			lines = append(lines, fmt.Sprintf(text(lang, "disk"), bar(used), used, d.Mount, float64(d.Free)/gb))
		}
	}
	return strings.Join(lines, "\n")
}

func icon(c docker.Container) string {
	switch {
	case c.Healthy():
		return "🟢"
	case c.Broken():
		return "🔴"
	}
	return "⚪️"
}

func (s Snapshot) containers(lang string) string {
	if s.DockerErr != nil {
		return "🔴 " + text(lang, "no_docker")
	}
	if len(s.Containers) == 0 {
		return text(lang, "none")
	}
	var lines []string
	for _, c := range s.Containers {
		lines = append(lines, icon(c)+" "+c.Name+"\n     "+c.Status)
	}
	return strings.Join(lines, "\n")
}

func (s Snapshot) services(lang string) string {
	if s.Services == nil {
		return text(lang, "no_list")
	}
	bad := s.failed()
	if len(bad) == 0 {
		return text(lang, "all_good")
	}
	return text(lang, "failed") + "\n• " + strings.Join(bad, "\n• ")
}
