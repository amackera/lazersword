package config

import (
	"os"
	"path/filepath"
	"strings"
)

// PiAgentDir is where Pi discovers global extensions and stores sessions.
func PiAgentDir(home string) string {
	if dir := os.Getenv("PI_CODING_AGENT_DIR"); dir != "" {
		return expandPiDir(home, dir)
	}
	return filepath.Join(home, ".pi", "agent")
}

// PiSessionDir is Pi's getDefaultSessionDirPath. An explicit session
// directory holds files directly, without the encoded project directory.
func PiSessionDir(home, cwd string) string {
	if dir := os.Getenv("PI_CODING_AGENT_SESSION_DIR"); dir != "" {
		return expandPiDir(home, dir)
	}
	project := strings.NewReplacer("/", "-", `\`, "-", ":", "-").Replace(strings.TrimPrefix(cwd, "/"))
	return filepath.Join(PiAgentDir(home), "sessions", "--"+project+"--")
}

func expandPiDir(home, dir string) string {
	if strings.HasPrefix(dir, "~/") {
		return filepath.Join(home, dir[2:])
	}
	return dir
}
