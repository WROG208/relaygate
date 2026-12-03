package cli

import (
	"bytes"
	"encoding/json"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/mvanhorn/agent-tincan/examples"
	"github.com/mvanhorn/agent-tincan/internal/svcdef"
)

// codexWake is the install tests' fixture wake: a script with the shape
// the shipped platform wakes had, so the install machinery is exercised
// without any platform's script in the tree.
func codexWake(t *testing.T) examples.WakeScript {
	t.Helper()
	return examples.WakeScript{
		Name: "codex", File: "codex-wake.sh", Source: "codex/codex-wake.sh",
		Script: []byte("#!/bin/sh\n# test wake\nexec codex exec \"$@\"\n"),
		Tool:   "codex",
		Notice: "Each wake runs codex exec with approvals off (approval_policy=never) and the network on.",
	}
}

func installForTest(t *testing.T, goos, cfgPath string, w examples.WakeScript) (listenInstallOptions, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("listen install writes POSIX services")
	}
	home := t.TempDir()
	o := listenInstallOptions{
		GOOS: goos, Home: home, Binary: "/opt/tin can/tincan", UID: 501,
		ConfigPath: cfgPath, Agent: "codex", DefaultConfig: filepath.Join(home, "default", "client.json"),
	}
	var out bytes.Buffer
	o.Out = &out
	if err := installListener(o, w); err != nil {
		t.Fatal(err)
	}
	return o, out.String()
}

// The service runs tincan listen with the wake script, as the agent whose
// config it names, under a label of its own.
func TestListenInstallDarwin(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "codex.json")
	o, out := installForTest(t, "darwin", cfg, codexWake(t))
	plist := filepath.Join(o.Home, "Library", "LaunchAgents", "com.agenttincan.listen.codex.plist")
	b, err := os.ReadFile(plist)
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	if strings.Contains(body, "__") {
		t.Fatalf("placeholder left:\n%s", body)
	}
	script := filepath.Join(filepath.Dir(cfg), "codex.listen", "codex-wake.sh")
	for _, want := range []string{
		"<string>com.agenttincan.listen.codex</string>",
		"<string>/opt/tin can/tincan</string>",
		"<string>listen</string>",
		"<string>--exec</string>",
		"<string>" + html.EscapeString(shellQuote(script)) + "</string>",
		"<key>TINCAN_CONFIG</key>",
		"<string>" + cfg + "</string>",
		"tincan-listen-codex.log",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("plist lacks %q:\n%s", want, body)
		}
	}
	for _, secret := range []string{"API_KEY", "TOKEN", "ALLOW_UNCONFINED"} {
		if strings.Contains(body, secret) {
			t.Errorf("plist mentions %s", secret)
		}
	}
	fi, err := os.Stat(script)
	if err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Fatalf("script not written executable: %v %v", fi, err)
	}
	for _, want := range []string{"approvals off", "network on", "wake.json", `"codex": {"method": "command"}`, "launchctl bootstrap gui/501 " + plist} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "approvals off") > strings.Index(out, "wrote") && strings.Contains(out, "wrote") {
		t.Errorf("the notice must come before anything is written:\n%s", out)
	}
}

func TestListenInstallLinux(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "codex.json")
	o, out := installForTest(t, "linux", cfg, codexWake(t))
	unit := filepath.Join(o.Home, ".config", "systemd", "user", "tincan-listen-codex.service")
	b, err := os.ReadFile(unit)
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	for _, want := range []string{`ExecStart="/opt/tin can/tincan" listen "--exec"`, `Environment="TINCAN_CONFIG=` + cfg + `"`, "Restart=always"} {
		if !strings.Contains(body, want) {
			t.Errorf("unit lacks %q:\n%s", want, body)
		}
	}
	if !strings.Contains(out, "systemctl --user") {
		t.Errorf("no start command:\n%s", out)
	}
}

// A script whose path has a space and an apostrophe still reaches sh -c,
// which tincan listen runs it through, as one path.
func TestListenInstallQuotesTheScript(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	dir := filepath.Join(t.TempDir(), "Ben's Configs")
	cfg := filepath.Join(dir, "codex.json")
	o, _ := installForTest(t, "linux", cfg, codexWake(t))
	script := filepath.Join(dir, "codex.listen", "codex-wake.sh")
	b, err := os.ReadFile(filepath.Join(o.Home, ".config", "systemd", "user", "tincan-listen-codex.service"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^ExecStart=.* "--exec" "((?:[^"\\]|\\.)*)"$`).FindSubmatch(b)
	if m == nil {
		t.Fatalf("no --exec in unit:\n%s", b)
	}
	exec_ := strings.NewReplacer(`%%`, `%`, `\"`, `"`, `\\`, `\`).Replace(string(m[1]))
	out, err := exec.Command("sh", "-c", "printf %s "+exec_).Output()
	if err != nil || string(out) != script {
		t.Fatalf("sh -c saw %q (%v), want %q", out, err, script)
	}
}

// Installing again never throws away the owner's edit.
func TestListenInstallKeepsEditedScript(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "codex.json")
	o, _ := installForTest(t, "linux", cfg, codexWake(t))
	script := filepath.Join(filepath.Dir(cfg), "codex.listen", "codex-wake.sh")
	edited := []byte("#!/bin/sh\n# my tighter wake\n")
	if err := os.WriteFile(script, edited, 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	o.Out = &out
	if err := installListener(o, codexWake(t)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(script); !bytes.Equal(b, edited) {
		t.Fatal("edited script was overwritten")
	}
	if !strings.Contains(out.String(), "left "+script) {
		t.Fatalf("output does not name the edited script:\n%s", out.String())
	}
}

func TestListenInstallRefusesUnjoined(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "c.json")
	o := listenInstallOptions{GOOS: "linux", Home: t.TempDir(), Binary: "/opt/tincan", ConfigPath: cfg, Out: &bytes.Buffer{}}
	if err := installListener(o, codexWake(t)); err == nil || !strings.Contains(err.Error(), "join") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(listenDir(cfg)); err == nil {
		t.Fatal("wrote files before refusing")
	}
	o.Agent = "bad name!"
	if err := installListener(o, codexWake(t)); err == nil || !strings.Contains(err.Error(), "cannot name a service") {
		t.Fatalf("invalid name: err = %v", err)
	}
	o.Agent = "codex"
	o.GOOS = "windows"
	if err := installListener(o, codexWake(t)); err == nil {
		t.Fatal("want a refusal on windows")
	}
}

func listenOptions(t *testing.T, goos, cfg string) listenInstallOptions {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("listen install writes POSIX services")
	}
	home := t.TempDir()
	return listenInstallOptions{
		GOOS: goos, Home: home, Binary: "/opt/tin can/tincan", UID: 501,
		ConfigPath: cfg, Agent: "codex", DefaultConfig: filepath.Join(home, "default", "client.json"),
		Out: &bytes.Buffer{},
	}
}

// Install replaces a script from an older release that nobody edited, and
// keeps a script it has no record of writing.
func TestListenInstallStaleAndUnstamped(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "codex.json")
	o, _ := installForTest(t, "linux", cfg, codexWake(t))
	dir := listenDir(cfg)
	script := filepath.Join(dir, "codex-wake.sh")
	old := []byte("#!/bin/sh\n# older release\n")
	if err := os.WriteFile(script, old, 0o755); err != nil {
		t.Fatal(err)
	}
	st, _ := readWakeStamp(dir)
	st.Files["codex-wake.sh"] = sha256Hex(old)
	if err := writeWakeStamp(dir, st); err != nil {
		t.Fatal(err)
	}
	o.Out = &bytes.Buffer{}
	if err := installListener(o, codexWake(t)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(script); !bytes.Equal(b, codexWake(t).Script) {
		t.Fatal("stale unedited script was not replaced")
	}
	if st, _ := readWakeStamp(dir); st.Files["codex-wake.sh"] != sha256Hex(codexWake(t).Script) {
		t.Fatal("stamp not updated")
	}

	if err := os.WriteFile(script, old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, listenStampFile)); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	o.Out = &out
	if err := installListener(o, codexWake(t)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(script); !bytes.Equal(b, old) || !strings.Contains(out.String(), "left "+script) {
		t.Fatalf("unstamped script not kept and named:\n%s", out.String())
	}
}

// Reinstalling keeps the environment the owner added to the service, on
// both service managers, and names it without printing its value.
func TestListenInstallKeepsOwnerEnv(t *testing.T) {
	const secret = "ghp_s3cret&<value>"
	for _, goos := range []string{"darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			cfg := filepath.Join(t.TempDir(), "codex.json")
			o, _ := installForTest(t, goos, cfg, codexWake(t))
			f := listenServiceFile(o.Home, goos, "codex")
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var edited string
			if goos == "darwin" {
				edited = strings.Replace(string(b), "    <key>TINCAN_CONFIG</key>", "    <key>COPILOT_GITHUB_TOKEN</key>\n    <string>"+html.EscapeString(secret)+"</string>\n    <key>TINCAN_CONFIG</key>", 1)
			} else {
				edited = strings.Replace(string(b), "Restart=always", "Environment=\"COPILOT_GITHUB_TOKEN="+secret+"\"\nEnvironment=TINCAN_WAKE_TIMEOUT=900\nRestart=always", 1)
			}
			if edited == string(b) {
				t.Fatal("test could not add the variable")
			}
			if err := os.WriteFile(f, []byte(edited), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(f, 0o600); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			o.Out = &out
			if err := installListener(o, codexWake(t)); err != nil {
				t.Fatal(err)
			}
			b, _ = os.ReadFile(f)
			if got := serviceEnv(b, goos, "COPILOT_GITHUB_TOKEN"); got != secret {
				t.Fatalf("COPILOT_GITHUB_TOKEN = %q after reinstall:\n%s", got, b)
			}
			if serviceEnv(b, goos, "TINCAN_CONFIG") != cfg {
				t.Errorf("TINCAN_CONFIG lost:\n%s", b)
			}
			if n := strings.Count(string(b), "TINCAN_CONFIG"); n != 1 {
				t.Errorf("TINCAN_CONFIG written %d times:\n%s", n, b)
			}
			if !strings.Contains(out.String(), "COPILOT_GITHUB_TOKEN") {
				t.Errorf("output does not name the kept variable:\n%s", out.String())
			}
			if strings.Contains(out.String(), "s3cret") {
				t.Errorf("output prints the value:\n%s", out.String())
			}
			if goos == "linux" {
				if !strings.Contains(string(b), `Environment="TINCAN_WAKE_TIMEOUT=900"`) || !strings.Contains(out.String(), "TINCAN_WAKE_TIMEOUT") {
					t.Errorf("unquoted assignment not kept:\n%s\n%s", b, out.String())
				}
			}
			if fi, _ := os.Stat(f); fi.Mode().Perm() != 0o600 {
				t.Errorf("mode = %v, want the owner's 0600", fi.Mode().Perm())
			}
		})
	}
}

// Reinstalling over a 0600 definition that holds the owner's token asks
// the service writer for 0600, so the file is never written with wider
// bits and chmodded after, and the published file is 0600.
func TestListenInstallWritesKeptTokenOwnerOnly(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			cfg := filepath.Join(t.TempDir(), "codex.json")
			o, _ := installForTest(t, goos, cfg, codexWake(t))
			f := listenServiceFile(o.Home, goos, "codex")
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var edited string
			if goos == "darwin" {
				edited = strings.Replace(string(b), "    <key>TINCAN_CONFIG</key>", "    <key>COPILOT_GITHUB_TOKEN</key>\n    <string>ghp_x</string>\n    <key>TINCAN_CONFIG</key>", 1)
			} else {
				edited = strings.Replace(string(b), "Restart=always", "Environment=\"COPILOT_GITHUB_TOKEN=ghp_x\"\nRestart=always", 1)
			}
			if edited == string(b) {
				t.Fatal("test could not add the variable")
			}
			if err := os.WriteFile(f, []byte(edited), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(f, 0o600); err != nil {
				t.Fatal(err)
			}
			var modes []os.FileMode
			orig := installServiceDef
			t.Cleanup(func() { installServiceDef = orig })
			installServiceDef = func(so svcdef.ServiceOptions, d svcdef.ServiceDef) (svcdef.ServiceResult, error) {
				modes = append(modes, d.Mode)
				return orig(so, d)
			}
			o.Out = &bytes.Buffer{}
			if err := installListener(o, codexWake(t)); err != nil {
				t.Fatal(err)
			}
			if len(modes) != 1 || modes[0] != 0o600 {
				t.Fatalf("service writer asked for modes %v, want [0600]", modes)
			}
			fi, err := os.Stat(f)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm() != 0o600 {
				t.Fatalf("published mode = %v, want 0600", fi.Mode().Perm())
			}
			if b, _ := os.ReadFile(f); serviceEnv(b, goos, "COPILOT_GITHUB_TOKEN") != "ghp_x" {
				t.Fatalf("token not kept:\n%s", b)
			}
		})
	}
}

// laterSubTable is a Codex config whose agent-tincan env sub-table comes
// after another server's table, which TOML allows. That server's own
// TINCAN_CONFIG and approval mode belong to it, not to agent-tincan.
func laterSubTable(mainKeys, pin string) string {
	return "[mcp_servers.agent-tincan]\ncommand = \"tincan\"\nargs = [\"mcp\"]\n" + mainKeys +
		"\n[mcp_servers.other]\ncommand = \"other\"\ndefault_tools_approval_mode = \"prompt\"\nenv = { TINCAN_CONFIG = \"/elsewhere/other.json\" }\n" +
		"\n[mcp_servers.agent-tincan.env]\nTINCAN_CONFIG = \"" + pin + "\"\n"
}

func geminiWake(t *testing.T) examples.WakeScript {
	t.Helper()
	w, err := examples.Wake("gemini-cli")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// writeAgyMCP writes agy's MCP config under home with the given servers.
func writeAgyMCP(t *testing.T, home string, servers map[string]any) string {
	t.Helper()
	p := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"mcpServers": servers})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func agyTincanEntry(cfg string) map[string]any {
	return map[string]any{"command": "/usr/local/bin/tincan", "args": []string{"mcp"}, "env": map[string]string{"TINCAN_CONFIG": cfg}, "disabled": false}
}

func geminiOptions(t *testing.T, goos string) listenInstallOptions {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "gemini-cli.json")
	o := listenOptions(t, goos, cfg)
	o.Agent = "gemini-cli"
	return o
}
