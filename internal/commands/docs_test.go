package commands

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

var shellWord = regexp.MustCompile(`"[^"]*"|\S+`)

// Every accounts, products and report example of the documentation must run,
// against a fake service. The setup examples need Google credentials.
func TestDocumentedExamplesRun(t *testing.T) {
	for _, file := range []string{"../../README.md", "../../CLAUDE.md"} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, line := range strings.Split(string(raw), "\n") {
			line, _, _ = strings.Cut(line, " #")
			if !regexp.MustCompile(`^merchant-cli (accounts|products|report) `).MatchString(line) {
				continue
			}
			n++
			args := shellWord.FindAllString(line, -1)[1:]
			for i, a := range args {
				args[i] = strings.Trim(a, `"`)
			}
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				f := setup(t)
				if _, _, err := run(t, args...); err != nil {
					t.Fatal(err)
				}
				if f.gotQuery != "" && regexp.MustCompile(`FROM \w*[A-Z]`).MatchString(f.gotQuery) {
					t.Errorf("table names are snake_case: %s", f.gotQuery)
				}
			})
		}
		if n == 0 {
			t.Errorf("%s: no example found", file)
		}
	}
}
