package inference

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"audiobook/backend/internal/config"

	"go.uber.org/zap"
)

// BuildFromConfig turns the active Controller configuration into the
// list of Specs the Manager should supervise. The returned
// `(ttsURL, asrURL)` are the URLs the dispatchers should use: if a
// local server is being managed here, its host/port is echoed back
// so the in-memory config stays consistent with what was actually
// spawned. If a spec is skipped (e.g. TTS in online-only mode) the
// configured URL is returned untouched.
//
// BuildFromConfig is a pure function: it never spawns anything. The
// caller (main.go) decides whether the Manager is even needed.
func BuildFromConfig(cfg config.Config, log *zap.Logger) (manager *Manager, ttsURL, asrURL string, err error) {
	ttsURL = cfg.TTSLocalURL
	asrURL = cfg.ASRLocalURL

	if !cfg.InferenceManageLocally {
		log.Info("inference.manage_locally = false; skipping in-process lifecycle management",
			zap.String("tts_local_url", ttsURL),
			zap.String("asr_local_url", asrURL),
		)
		return nil, ttsURL, asrURL, nil
	}

	python, err := resolvePython(cfg.InferencePython)
	if err != nil {
		return nil, ttsURL, asrURL, err
	}
	workDir, err := resolveWorkingDir(cfg.InferenceWorkingDir)
	if err != nil {
		return nil, ttsURL, asrURL, err
	}
	pythonPath, err := resolvePythonPath(cfg.InferencePythonPath, workDir)
	if err != nil {
		return nil, ttsURL, asrURL, err
	}

	manager = New(log)

	// ── TTS ──
	if needsLocalTTS(cfg) {
		host, port := splitHostPort(cfg.TTSLocalURL, "127.0.0.1", 8791)
		spec := Spec{
			Kind:        KindTTS,
			DisplayName: "TTS 模型服务（Qwen3-TTS）",
			Command:     python,
			Args:        []string{"-m", "audiobook_inference", "tts"},
			WorkingDir:  workDir,
			HealthURL:   HealthURLFor(host, port),
			StartupHint: 60 * time.Second,
			Env:         ttsEnv(pythonPath, host, port, cfg),
		}
		manager.Add(spec)
		ttsURL = ServiceURLFor(host, port)
	}

	// ── ASR ──
	if needsLocalASR(cfg) {
		host, port := splitHostPort(cfg.ASRLocalURL, "127.0.0.1", 8792)
		spec := Spec{
			Kind:        KindASR,
			DisplayName: "ASR 模型服务（faster-whisper）",
			Command:     python,
			Args:        []string{"-m", "audiobook_inference", "asr"},
			WorkingDir:  workDir,
			HealthURL:   HealthURLFor(host, port),
			StartupHint: 60 * time.Second,
			Env:         asrEnv(pythonPath, host, port, cfg),
		}
		manager.Add(spec)
		asrURL = ServiceURLFor(host, port)
	}

	return manager, ttsURL, asrURL, nil
}

// needsLocalTTS is true when the user has opted into local or auto
// mode and supplied a local URL.
func needsLocalTTS(cfg config.Config) bool {
	return (cfg.TTSBackend == "local" || cfg.TTSBackend == "auto") && cfg.TTSLocalURL != ""
}

func needsLocalASR(cfg config.Config) bool {
	return cfg.ASREnabled && (cfg.ASRBackend == "local" || cfg.ASRBackend == "auto") && cfg.ASRLocalURL != ""
}

// ttsEnv builds the env-var slice the Python TTS server expects.
// Every AUDIOBOOK_TTS_* setting from config.go is mirrored here.
func ttsEnv(pythonPath, host string, port int, cfg config.Config) []string {
	env := []string{
		"PYTHONUNBUFFERED=1",
		"PYTHONDONTWRITEBYTECODE=1",
		"PYTHONPATH=" + pythonPath,
		"AUDIOBOOK_TTS_HOST=" + host,
		"AUDIOBOOK_TTS_PORT=" + strconv.Itoa(port),
		"AUDIOBOOK_TTS_MODEL_PRESET=" + cfg.TTSModelPreset,
		"AUDIOBOOK_TTS_MODEL_CLONE=" + cfg.TTSModelClone,
		"AUDIOBOOK_TTS_MODEL_DESIGN=" + cfg.TTSModelDesign,
		"AUDIOBOOK_TTS_DEVICE=" + cfg.TTSDevice,
		"AUDIOBOOK_TTS_DTYPE=" + cfg.TTSDType,
		"AUDIOBOOK_TTS_ATTENTION=" + cfg.TTSAttention,
		"AUDIOBOOK_MODEL_CACHE=" + cfg.ModelCache,
	}
	return env
}

func asrEnv(pythonPath, host string, port int, cfg config.Config) []string {
	env := []string{
		"PYTHONUNBUFFERED=1",
		"PYTHONDONTWRITEBYTECODE=1",
		"PYTHONPATH=" + pythonPath,
		"AUDIOBOOK_ASR_HOST=" + host,
		"AUDIOBOOK_ASR_PORT=" + strconv.Itoa(port),
		"AUDIOBOOK_ASR_MODEL_SMALL=" + cfg.ASRModel,
		"AUDIOBOOK_ASR_MODEL_MEDIUM=" + cfg.ASRModelMedium,
		"AUDIOBOOK_ASR_DEVICE=" + cfg.ASRDevice,
		"AUDIOBOOK_ASR_COMPUTE_TYPE=" + cfg.ASRComputeType,
		"AUDIOBOOK_ASR_CPU_THREADS=" + strconv.Itoa(cfg.ASRCPUThreads),
		"AUDIOBOOK_ASR_SMALL_BEAM_SIZE=" + strconv.Itoa(cfg.ASRSmallBeamSize),
		"AUDIOBOOK_ASR_MEDIUM_BEAM_SIZE=" + strconv.Itoa(cfg.ASRMediumBeamSize),
		"AUDIOBOOK_MODEL_CACHE=" + cfg.ModelCache,
	}
	return env
}

// resolvePython picks the Python interpreter: explicit config wins;
// otherwise we look for the interpreter on PATH. The search order
// favours POSIX names first and then the Windows-specific launcher
// (`py`) so the same code works on both platforms.
func resolvePython(explicit string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err == nil {
			return explicit, nil
		}
		return "", fmt.Errorf("inference.python 指向的路径不存在：%s", explicit)
	}
	for _, name := range []string{"python3", "python", "py"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("未在 PATH 中找到 python3 / python / py；请通过 inference.python 指定")
}

// resolveWorkingDir picks where the child should run. We need a
// directory the child can chdir into so its relative imports work
// (`audiobook_inference` lives at <root>/inference/src/...). In
// practice the Controller is always run from the project root, so
// the current working directory is correct; we just sanity-check
// that it actually exists.
func resolveWorkingDir(explicit string) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		if info, err := os.Stat(abs); err == nil && info.IsDir() {
			return abs, nil
		}
		return "", fmt.Errorf("inference.working_dir 不是有效目录：%s", abs)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return cwd, nil
}

// resolvePythonPath finds the directory that contains
// `audiobook_inference/`. We try a few common locations so the
// Controller works regardless of where it is launched from:
//
//  1. <cwd>/inference/src (canonical layout when run from project
//     root).
//  2. <exe-dir>/inference/src (helps in frozen / single-binary
//     deployments).
//  3. <cwd>/../inference/src and <cwd>/../../inference/src so a
//     developer who `cd backend && go run .` still finds the
//     package.
//  4. An explicit `inference.python_path` override.
func resolvePythonPath(explicit, workDir string) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(filepath.Join(abs, "audiobook_inference")); err == nil {
			return abs, nil
		}
		return "", fmt.Errorf("inference.python_path 下找不到 audiobook_inference 包：%s", abs)
	}
	candidates := []string{
		filepath.Join(workDir, "inference", "src"),
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "inference", "src"))
	}
	// Walk up a couple of parent directories. Useful when the
	// binary is launched from `backend/` directly during dev.
	for _, upLevels := range []int{1, 2} {
		up := workDir
		for i := 0; i < upLevels; i++ {
			up = filepath.Dir(up)
		}
		if up != workDir && up != "" {
			candidates = append(candidates, filepath.Join(up, "inference", "src"))
		}
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "audiobook_inference")); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("找不到 audiobook_inference 包；尝试过 %s", strings.Join(candidates, ", "))
}

// splitHostPort parses http://host:port/... and returns (host, port).
// Falls back to the supplied defaults when the URL is empty or
// malformed so the worst case is "127.0.0.1:8791" — the canonical
// TTS service port.
func splitHostPort(rawURL, defHost string, defPort int) (string, int) {
	if rawURL == "" {
		return defHost, defPort
	}
	// strip scheme
	s := rawURL
	if idx := strings.Index(s, "://"); idx >= 0 {
		s = s[idx+3:]
	}
	if idx := strings.Index(s, "/"); idx >= 0 {
		s = s[:idx]
	}
	host, port, err := split(s, ":")
	if err != nil || host == "" {
		return defHost, defPort
	}
	if port <= 0 || port > 65535 {
		return host, defPort
	}
	return host, port
}

// split is a tiny stdlib-free host:port parser. Returns an error on
// malformed input so splitHostPort can fall back to defaults.
func split(s, sep string) (string, int, error) {
	idx := strings.LastIndex(s, sep)
	if idx < 0 {
		return s, 0, fmt.Errorf("no %q", sep)
	}
	host := s[:idx]
	portStr := s[idx+1:]
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return host, 0, err
	}
	return host, port, nil
}
