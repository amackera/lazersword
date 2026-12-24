// Package updates reads the installed and published versions of agent CLIs.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Result describes one profile on the host. An empty Available means the
// release could not be established, never that the installation is current.
type Result struct {
	Profile   string `json:"profile"`
	Installed string `json:"installed,omitempty"`
	Available string `json:"available,omitempty"`
	Method    string `json:"method"`
	Detail    string `json:"detail,omitempty"`
	Outdated  bool   `json:"outdated"`
}

// CanUpdate reports whether this installation has a supported updater.
// The method is for display only; never interpret it as a command.
func (r Result) CanUpdate() bool {
	return r.Profile == "codex" && r.Method == "codex update" ||
		r.Profile == "claude" && (r.Method == "automatic" || r.Method == "claude update")
}

// Reached reports whether the installed release meets the target of a
// previous check, even if the feed has changed or is now unavailable.
func (r Result) Reached(target string) bool {
	return release.MatchString(r.Installed) && release.MatchString(target) && !newer(target, r.Installed)
}

// Checker uses the host's PATH and the public release feeds by default.
type Checker struct {
	client *http.Client
}

const (
	codexLatest    = "https://registry.npmjs.org/@openai/codex/latest"
	claudeReleases = "https://downloads.claude.ai/claude-code-releases/"
	casks          = "https://formulae.brew.sh/api/cask/"
)

var (
	release       = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
	updateCommand = regexp.MustCompile(`(?m)^[ \t]*update[ \t]+`)
)

// Check inspects a direct invocation of a known agent, never a shell command.
// Run from home so tools like asdf see the host installation, not a project's.
func (c *Checker) Check(ctx context.Context, profile, command string) Result {
	r := Result{Profile: profile, Method: "unmanaged"}
	if (profile != "claude" && profile != "codex") || filepath.Base(command) != profile || command != profile && !filepath.IsAbs(command) {
		r.Detail = "unsupported command"
		return r
	}
	path, err := exec.LookPath(command)
	if err != nil {
		r.Detail = "not installed"
		return r
	}
	home, err := os.UserHomeDir()
	if err != nil {
		r.Detail = "cannot determine user home"
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	run := func(arg string) string {
		cmd := exec.CommandContext(ctx, path, arg)
		cmd.Dir = home
		cmd.WaitDelay = time.Second
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	v := run("--version")
	if profile == "codex" {
		v = strings.TrimPrefix(v, "codex-cli ")
	} else {
		v = strings.TrimSuffix(v, " (Claude Code)")
	}
	// Only compare published stable versions. Do not recommend a stable
	// update to someone deliberately running a prerelease or a local build.
	if !release.MatchString(v) || v == "0.0.0" {
		r.Detail = "cannot determine stable version"
		return r
	}
	r.Installed = v
	real, _ := filepath.EvalSymlinks(path)
	var url, minimum string
	if profile == "codex" {
		// Older Codex releases can interpret an unknown subcommand as a prompt.
		if updateCommand.MatchString(run("--help")) {
			r.Method = "codex update"
		} else {
			r.Detail = "update through the original installer"
		}
		url = codexLatest
		if strings.Contains(real, "/Caskroom/codex/") {
			url = casks + "codex.json"
		}
	} else {
		url, minimum = r.claudeSource(home, real)
	}
	if url == "" {
		return r
	}
	available, err := c.latest(ctx, url)
	switch {
	case err != nil:
		if r.Detail != "" {
			r.Detail += " · "
		}
		r.Detail += "release check failed"
	case minimum != "" && newer(minimum, available):
		r.Detail = "release below configured minimumVersion"
	default:
		r.Available = available
		r.Outdated = newer(available, r.Installed)
	}
	return r
}

// Claude's native installation manages a symlink to a versioned binary.
// Other installations have their own release channels and package managers.
func (r *Result) claudeSource(home, real string) (url, minimum string) {
	for _, cask := range []string{"claude-code", "claude-code@latest"} {
		if strings.Contains(real, "/Caskroom/"+cask+"/") {
			r.Detail = "brew upgrade " + cask
			return casks + cask + ".json", ""
		}
	}
	if strings.Contains(real, "/node_modules/@anthropic-ai/claude-code/") {
		r.Detail = "update with your Node package manager"
		return "https://registry.npmjs.org/@anthropic-ai/claude-code/latest", ""
	}
	versions, err := filepath.EvalSymlinks(filepath.Join(home, ".local/share/claude/versions"))
	if err != nil || real != filepath.Join(versions, r.Installed) {
		r.Detail = "update through the original installer"
		return "", ""
	}

	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		dir = filepath.Join(home, ".claude")
	}
	var settings struct {
		Channel string            `json:"autoUpdatesChannel"`
		Minimum string            `json:"minimumVersion"`
		Env     map[string]string `json:"env"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err == nil {
		err = json.Unmarshal(data, &settings)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		r.Detail = "cannot read Claude settings"
		return "", ""
	}
	if settings.Channel == "" {
		settings.Channel = "latest"
	}
	if (settings.Channel != "stable" && settings.Channel != "latest") || settings.Minimum != "" && !release.MatchString(settings.Minimum) {
		r.Detail = "unknown Claude release settings"
		return "", ""
	}
	disabled := func(key string) bool {
		for _, value := range []string{os.Getenv(key), settings.Env[key]} {
			if value == "1" || strings.EqualFold(value, "true") {
				return true
			}
		}
		return false
	}
	switch {
	case disabled("DISABLE_UPDATES"):
		r.Detail = "updates disabled"
		return "", ""
	case disabled("DISABLE_AUTOUPDATER"):
		r.Method = "claude update"
	default:
		r.Method = "automatic"
	}
	return claudeReleases + settings.Channel, settings.Minimum
}

func (c *Checker) latest(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	client := c.client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("release feed: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	if err != nil {
		return "", err
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if strings.HasPrefix(url, claudeReleases) {
		pkg.Version = strings.TrimPrefix(strings.TrimSpace(string(body)), "v")
	} else if err := json.Unmarshal(body, &pkg); err != nil {
		return "", err
	}
	if !release.MatchString(pkg.Version) {
		return "", errors.New("invalid release version")
	}
	return pkg.Version, nil
}

// newer compares two validated numeric release triples.
func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range x {
		l, _ := strconv.Atoi(x[i])
		r, _ := strconv.Atoi(y[i])
		if l != r {
			return l > r
		}
	}
	return false
}
