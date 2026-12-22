package pi

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/pavp/bushi/internal/permission"
)

// Permissions answers /bushi:permissions: with a rule, what keeps it from being added to a list or removed, and
// without one, what each rule does. The extension changes the file, since the agent can run any bushi command.
func Permissions(in io.Reader, out io.Writer, dir string) error {
	var asked struct {
		List, Rule, PermissionMode string
		SessionRules               []string
	}
	if err := json.NewDecoder(in).Decode(&asked); err != nil {
		return err
	}
	answer := func(notice string) error { return json.NewEncoder(out).Encode(reply{Notice: notice}) }
	rules, err := readPermissions(dir)
	if err != nil {
		problem, remedy := unusable(dir, err)
		return answer("bushi: " + problem + ": " + remedy)
	}
	if asked.Rule != "" {
		problem := ruleProblem(asked.List, asked.Rule)
		if asked.List == "remove" || problem == "" {
			return nil
		}
		return answer(fmt.Sprintf("bushi: %s was not added to %s, where it would have no effect: %s", visible(asked.Rule), asked.List, problem))
	}
	if asked.PermissionMode != "" {
		rules.DefaultMode = asked.PermissionMode
	}
	mode, _ := rules.mode()
	asks, allows := "Asked about each time", "Run without asking"
	switch mode {
	case refuseMode:
		asks = "Refused in dontAsk mode"
	case bypassMode:
		allows = "Allowed, with no effect in bypassPermissions mode"
	}
	report := fmt.Sprintf("Permission rules of %s, in %s mode\n", permissionsPath(dir), mode)
	for _, list := range []struct {
		name, does string
		rules      []string
	}{{"deny", "Refused", rules.Deny}, {"ask", asks, rules.Ask}, {"allow", allows, rules.Allow}, {"", "Run without asking until this session ends", asked.SessionRules}} {
		if len(list.rules) == 0 {
			continue
		}
		report += "\n" + list.does + ":\n"
		for _, rule := range list.rules {
			report += "  " + visible(rule)
			if problem := ruleProblem(list.name, rule); problem != "" && list.name != "" {
				report += " (has no effect: " + problem + ")"
			}
			report += "\n"
		}
	}
	if !strings.Contains(report, ":\n") {
		report += "\nNo rules\n"
	}
	return answer(report + "\n/bushi:permissions deny, ask or allow with a rule after it adds the rule, and /bushi:permissions remove with a rule removes it")
}

// ruleProblem says why a rule of a list has no effect, empty when it has one.
func ruleProblem(list, rule string) string {
	// Its own name lets a rule deny only what runs in the background.
	if name, _, _ := strings.Cut(rule, "("); ruleTools[name] != "" && name != backgroundTool {
		return "rules name this tool " + ruleTools[name]
	}
	if list == "allow" && permission.NeverAllowed(rule) {
		return "what sets shell variables is always asked about"
	}
	return permission.RuleProblem(rule)
}
