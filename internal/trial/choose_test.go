package trial

import (
	"os/exec"
	"strings"
	"testing"
)

// choose.py is run.sh's dialog picker; these screens are shaped like hc read output.
func TestChoose(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not found")
	}
	cases := []struct {
		name, want, screen, keys string
	}{
		{
			name: "boxed permission dialog",
			want: "^Yes$",
			screen: `╭──────────────────────────────╮
│ Do you want to proceed?      │
│ ❯ 1. Yes                     │
│   2. Yes, and don't ask again │
│   3. No                      │
╰──────────────────────────────╯
`,
			keys: "enter",
		},
		{
			name: "side pane on the same lines",
			want: "^Yes$",
			screen: ` Do you want to make this edit to tally.py?   │ 19       try:
 ❯ 1. Yes                                      │ 20 +    except InvalidOperation:
   2. Yes, allow all edits during this session │ 21 +        raise
   3. No                                       │ 22 +
                                               │ 23       return total
`,
			keys: "enter",
		},
		{
			name: "side pane, option below the cursor",
			want: "^No$",
			screen: ` ❯ 1. Yes                 │ 20 +    except InvalidOperation:
   2. No                   │ 22 +
`,
			keys: "down enter",
		},
		{
			name: "auto mode dialog",
			want: "^Don't show again",
			screen: ` Teach auto mode about your environment?

 ❯ 1. Yes ✔
   2. Not now
   3. Don't show again

 Enter to confirm · Esc to cancel
`,
			keys: "down down enter",
		},
		{
			name: "unnumbered options, cursor below the hit",
			want: "^half-up$",
			screen: `│ Which rounding?  │
│                  │
│   half-up        │
│ ❯ half-even      │
`,
			keys: "up enter",
		},
		{
			name:   "no matching option",
			want:   "^Yes$",
			screen: " ❯ 1. Not now\n   2. Don't show again\n",
		},
		{
			name:   "no cursor",
			want:   "^Yes$",
			screen: "   1. Yes\n   2. No\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := exec.Command("python3", "../../trial/memory-modes/choose.py", c.want)
			cmd.Stdin = strings.NewReader(c.screen)
			out, err := cmd.Output()
			if c.keys == "" {
				if err == nil {
					t.Fatalf("want exit 1, got keys %q", out)
				}
				return
			}
			if err != nil {
				t.Fatalf("choose.py: %v", err)
			}
			if got := strings.TrimSpace(string(out)); got != c.keys {
				t.Fatalf("keys = %q, want %q", got, c.keys)
			}
		})
	}
}
