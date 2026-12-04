package jobs

import (
	"cmp"
	"path/filepath"
	"strings"

	"driver/internal/store"
)

// ShellQuote wraps s in single quotes for sh, escaping embedded quotes.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ThreadLaunchCommand assembles the sh command a thread's tmux session runs:
//
//	env DRIVER_JOB_DIR='<thread dir>' DRIVER_JOB_SLUG='<slug>' DRIVER_SERVE='http://127.0.0.1:<port>' \
//	  <pi> --session '<sessionFile>' --name '<name>' [--model '<model>'] \
//	  -e '<home>/ext/driver.ts' <DRIVER_PI_FLAGS>
//
// No prompt unless one is given (a retry resumes a turn pi was cut off in
// with `-- 'continue'`): pi opens at its editor and the thread is briefed in
// its pane. The same command serves a new thread (sessionFile is a fresh
// `<thread dir>/session.jsonl`), a reactivate and a retry (the thread's
// current session file, which pi resumes; pi may have moved off session.jsonl
// with a /fork or /new of its own — the tick follows it, see
// daemon.followThreadSession). The model is the thread's own, else its
// project's. pi's session name is the project's display name, with the
// thread's after it when the thread has a name of its own, so pi's footer
// reads as the board does.
func (c Config) ThreadLaunchCommand(j *store.Job, t *store.Thread, piBin, sessionFile string, prompt ...string) string {
	return c.launchCommand(j, ThreadPiName(j, t), cmp.Or(t.Model, j.Model), piBin, filepath.Dir(sessionFile), sessionFile, prompt...)
}

func ThreadPiName(j *store.Job, t *store.Thread) string {
	if t.Name == j.DisplayName() {
		return t.Name
	}
	return j.DisplayName() + " · " + t.Name
}

func (c Config) launchCommand(j *store.Job, name, model, piBin, jobDir, sessionFile string, prompt ...string) string {
	words := []string{
		"env",
		"DRIVER_JOB_DIR=" + ShellQuote(jobDir),
		"DRIVER_JOB_SLUG=" + ShellQuote(j.Slug),
		"DRIVER_SERVE=" + ShellQuote(c.ServeURL()),
		ShellQuote(piBin),
		"--session", ShellQuote(sessionFile),
		"--name", ShellQuote(name),
	}
	if model != "" {
		words = append(words, "--model", ShellQuote(model))
	}
	words = append(words, "-e", ShellQuote(c.ExtPath()))
	for _, f := range c.PiFlags {
		words = append(words, ShellQuote(f))
	}
	if len(prompt) > 0 {
		words = append(words, "--")
		for _, p := range prompt {
			words = append(words, ShellQuote(p))
		}
	}
	return strings.Join(words, " ")
}
