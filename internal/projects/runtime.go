package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// A project without a Dockerfile runs from its own folder: the image holds only
// the libraries. So files that the project writes, such as a small database,
// stay in the folder when the image is built again.
var (
	pythonStarts = []string{"main.py", "bot.py", "app.py", "run.py", "__main__.py"}
	nodeStarts   = []string{"index.js", "bot.js", "main.js", "app.js", "index.mjs"}
)

func firstFile(dir string, names []string) string {
	for _, n := range names {
		if isFile(filepath.Join(dir, n)) {
			return n
		}
	}
	return ""
}

// startScript reports whether package.json says how to start the program.
func startScript(dir string) bool {
	var p struct{ Scripts map[string]string }
	raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
	return err == nil && json.Unmarshal(raw, &p) == nil && p.Scripts["start"] != ""
}

// dockerfile returns the lines that prepare and start a Python or Node.js
// program, or nil if the folder contains neither.
func dockerfile(dir string) []string {
	if isFile(filepath.Join(dir, "package.json")) {
		command := `["npm", "start"]`
		if !startScript(dir) {
			start := firstFile(dir, nodeStarts)
			if start == "" {
				return nil
			}
			command = `["node", "` + start + `"]`
		}
		// Node.js also looks for libraries in the parent folder, here /srv.
		return []string{"FROM node:22-slim", "WORKDIR /srv", "COPY package*.json ./", "RUN npm install --omit=dev --no-audit --no-fund", "WORKDIR /srv/app", "CMD " + command}
	}
	start := firstFile(dir, pythonStarts)
	if start == "" {
		return nil
	}
	lines := []string{"FROM python:3.12-slim", "ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1", "WORKDIR /srv/app"}
	if isFile(filepath.Join(dir, "requirements.txt")) {
		lines = append(lines, "COPY requirements.txt /tmp/", "RUN pip install --no-cache-dir -r /tmp/requirements.txt")
	}
	return append(lines, `CMD ["python", "`+start+`"]`)
}

// runnable reports whether the panel knows how to start the folder.
func runnable(dir string) bool {
	return composeFile(dir) != "" || isFile(filepath.Join(dir, "Dockerfile")) || dockerfile(dir) != nil
}

// generated is the Compose file of a project that has none.
func generated(dir, port string) string {
	s := "services:\n  app:\n"
	if isFile(filepath.Join(dir, "Dockerfile")) {
		s += "    build: .\n"
	} else {
		s += "    build:\n      context: .\n      dockerfile_inline: |\n        " + strings.Join(dockerfile(dir), "\n        ") + "\n"
		s += "    volumes:\n      - .:/srv/app\n    init: true\n"
	}
	s += "    restart: unless-stopped\n    env_file:\n      - path: .env\n        required: false\n"
	if port != "" {
		if !strings.Contains(port, ":") {
			port += ":" + port
		}
		s += "    ports:\n      - \"" + port + "\"\n"
	}
	return s
}

// setEnv replaces or adds one setting and keeps all other lines.
func setEnv(content, key, value string) string {
	line := key + "=" + value
	var out []string
	found := false
	for l := range strings.Lines(content) {
		l = strings.TrimRight(l, "\r\n")
		name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(l), "export "), "=")
		if strings.TrimSpace(name) == key {
			if found {
				continue
			}
			l, found = line, true
		}
		out = append(out, l)
	}
	if !found {
		out = append(out, line)
	}
	return strings.Join(out, "\n") + "\n"
}
