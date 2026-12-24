package bot

import (
	"fmt"
	"strings"

	"github.com/Mirkomol/RasPiMen/internal/docker"
)

// Every text as {Uzbek, English}. In Uzbek the letter o' is always written as ö.
var texts = map[string][2]string{
	"cmd_status":   {"📊 Holat", "📊 Status"},
	"cmd_docker":   {"🐳 Docker", "🐳 Docker"},
	"cmd_services": {"⚙️ Servislar", "⚙️ Services"},
	"hello": {
		"✅ Bot ulandi.\n\nKonteyner yoki servis töxtasa, Docker ishlamay qolsa, disk yoki xotira tölsa, Pi qizib ketsa yoki öchib yonsa, shu yerga xabar keladi. Har kuni qisqa hisobot ham yuboraman.\n\nHolatni pastdagi tugmalar bilan köring. 🐳 Docker orqali konteyner logini ochish va uni qayta ishga tushirish mumkin.",
		"✅ The bot is connected.\n\nYou will get a message here when a container or service stops, Docker fails, the disk or memory fills up, the Pi overheats or it restarts. There is also a short daily report.\n\nUse the buttons below to see the current state. 🐳 Docker lets you read the log of a container and restart it.",
	},
	"help": {
		"/status – umumiy holat\n/docker – konteynerlar\n/services – ishdan chiqqan servislar",
		"/status – overview\n/docker – containers\n/services – failed services",
	},
	"booted": {"🔌 Pi yondi va ishlayapti.", "🔌 The Pi has started and is running."},

	"btn_restart":    {"🔄 Qayta ishga tushirish", "🔄 Restart"},
	"btn_logs":       {"📄 Log", "📄 Log"},
	"btn_back":       {"← Konteynerlar", "← Containers"},
	"btn_yes":        {"✅ Ha", "✅ Yes"},
	"btn_no":         {"Yöq", "No"},
	"choose":         {"Konteynerni tanlang:", "Choose a container:"},
	"gone":           {"Bu konteyner endi yöq yoki qayta yaratilgan.", "This container no longer exists or was created again."},
	"sure":           {"Qayta ishga tushirilsinmi? U bir necha soniya ishlamay turadi.", "Restart it? It will be unavailable for a few seconds."},
	"working":        {"Bajarilmoqda…", "Working…"},
	"restarted":      {"Qayta ishga tushirildi.", "Restarted."},
	"restart_failed": {"Qayta ishga tushirib bölmadi:", "Could not restart:"},
	"log_empty":      {"Log bösh.", "The log is empty."},

	"report":        {"☀️ Kunlik hisobot", "☀️ Daily report"},
	"max_temp":      {"24 soatdagi eng yuqori harorat: %.0f °C", "Highest temperature in 24 hours: %.0f °C"},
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

	"uptime":     {"Ishlayapti: %d kun %d soat %d daqiqa", "Uptime: %d d %d h %d min"},
	"cpu":        {"Protsessor: %.0f%%", "CPU: %.0f%%"},
	"memory":     {"Xotira: %.1f / %.1f GB", "Memory: %.1f / %.1f GB"},
	"temp":       {"Harorat: %.0f °C", "Temperature: %.0f °C"},
	"disk":       {"Disk %s: %.0f%% band, %.0f GB bösh", "Disk %s: %.0f%% used, %.0f GB free"},
	"running":    {"Konteynerlar: %d tadan %d tasi ishlayapti", "Containers: %[2]d of %[1]d running"},
	"none":       {"Konteynerlar yöq.", "There are no containers."},
	"no_docker":  {"Docker örnatilmagan yoki ishlamayapti.", "Docker is not installed or not running."},
	"no_list":    {"Servislar röyxatini olib bölmadi.", "Could not read the list of services."},
	"all_good":   {"✅ Ishdan chiqqan servis yöq.", "✅ No service has failed."},
	"failed":     {"🔴 Ishdan chiqqan servislar:", "🔴 Failed services:"},
	"some_wrong": {"⚠️ Ishdan chiqqan servislar: %s", "⚠️ Failed services: %s"},
}

func text(lang, key string) string {
	if lang == "en" {
		return texts[key][1]
	}
	return texts[key][0]
}

const gb = 1 << 30

func (s Snapshot) status(lang string) string {
	up := s.Info.UptimeSeconds
	lines := []string{"🖥 " + s.Info.Hostname, fmt.Sprintf(text(lang, "uptime"), up/86400, up%86400/3600, up%3600/60)}
	add := func(key string, args ...any) { lines = append(lines, fmt.Sprintf(text(lang, key), args...)) }
	if m := s.Sample; m != nil {
		add("cpu", m.CPU)
		add("memory", float64(m.MemUsed)/gb, float64(m.MemTotal)/gb)
		if m.Temp != nil {
			add("temp", *m.Temp)
		}
	}
	for _, d := range s.Info.Disks {
		if !strings.HasPrefix(d.Mount, "/boot") {
			add("disk", d.Mount, share(d.Used, d.Total), float64(d.Free)/gb)
		}
	}
	if s.DockerErr != nil {
		add("no_docker")
	} else {
		running := 0
		for _, c := range s.Containers {
			if healthy(c) {
				running++
			}
		}
		add("running", len(s.Containers), running)
	}
	if bad := s.failed(); len(bad) > 0 {
		add("some_wrong", strings.Join(bad, ", "))
	}
	return strings.Join(lines, "\n")
}

func icon(c docker.Container) string {
	switch {
	case healthy(c):
		return "🟢"
	case broken(c):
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
