package jobs

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestPasteIntoManyPanesAtOnce(t *testing.T) {
	_, _, work := threadsFixture(t)
	tm := NewTmux()
	const panes, rounds = 6, 4
	files := make([]string, panes)
	for i := range panes {
		files[i] = filepath.Join(work, fmt.Sprintf("typed-%d", i))
		if err := tm.NewSession(fmt.Sprintf("paste-%d", i), work, "w", "paste", "cat > "+ShellQuote(files[i])); err != nil {
			t.Fatal(err)
		}
	}
	for r := range rounds {
		var wg sync.WaitGroup
		errs := make([]error, panes)
		for i := range panes {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if i%2 == 0 {
					errs[i] = tm.PasteOnly(fmt.Sprintf("paste-%d", i), fmt.Sprintf("pane %d round %d\n", i, r))
				} else {
					errs[i] = tm.Paste(fmt.Sprintf("paste-%d", i), fmt.Sprintf("pane %d round %d", i, r))
				}
			}()
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d, pane %d: %v", r, i, err)
			}
		}
	}
	for i := range panes {
		var want []string
		for r := range rounds {
			want = append(want, fmt.Sprintf("pane %d round %d", i, r))
		}
		waitFor(t, fmt.Sprintf("pane %d's lines", i), func() bool {
			return strings.Count(readFile(files[i]), "\n") >= rounds
		})
		if got := strings.TrimSpace(readFile(files[i])); got != strings.Join(want, "\n") {
			t.Fatalf("pane %d got another pane's paste:\n%s", i, got)
		}
	}
	if out, _ := tm.run("list-buffers", "-F", "#{buffer_name}"); strings.Contains(out, "driver-paste") {
		t.Fatalf("a paste's buffer was left behind: %s", out)
	}
}
