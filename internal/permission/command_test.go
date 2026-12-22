package permission

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/content"
)

type commandCase struct {
	rule    string
	matches []string
	misses  []string
}

func checkCommands(t *testing.T, cases []commandCase) {
	t.Helper()
	for _, c := range cases {
		for _, command := range append(slices.Clone(c.matches), c.misses...) {
			want := slices.Contains(c.matches, command)
			rule, denied := DeniedCommand([]string{"Bash(unrelated)", c.rule}, command, Dirs{})
			if denied != want || denied && rule != c.rule {
				t.Errorf("%s on %q: denied %v by %q, want %v", c.rule, command, denied, rule, want)
			}
		}
	}
}

func TestCommandRulesFollowTheDocumentedWildcards(t *testing.T) {
	checkCommands(t, []commandCase{
		{"Bash", []string{"ls", "npm test"}, nil},
		{"Bash(*)", []string{"ls", "npm test"}, nil},
		{"*", []string{"ls"}, nil},
		{"PowerShell", nil, []string{"ls"}},
		{"Bash(npm run build)", []string{"npm run build"}, []string{"npm run build --watch"}},
		{"Bash(npm run *)", []string{"npm run build", "npm run test --watch", "npm run"}, []string{"npm install"}},
		{"Bash(git log * main)", []string{"git log --oneline main", "git log -5 main"}, []string{"git log main", "git push origin main"}},
		{"Bash(git * main)", []string{"git merge main", "git push origin main", "git -c core.fsmonitor=x diff main"}, []string{"git log"}},
		{"Bash(* --version)", []string{"node --version", "bash -c 'echo hi' --version"}, []string{"node -v"}},
		{"Bash(ls *)", []string{"ls -la", "ls"}, []string{"lsof"}},
		{"Bash(ls:*)", []string{"ls -la", "ls"}, []string{"lsof"}},
		{"Bash(ls*)", []string{"ls -la", "lsof"}, nil},
		{"Bash(* --help *)", []string{"npm --help x"}, []string{"npm --help"}},
		{"Bash(git:* push)", nil, []string{"git push", "git origin push"}},
		{"Bash(;)", nil, []string{"ls", "ls; $((1 $op 2))"}},
		{"Bash(* )", nil, []string{"ls"}},
		{"Bash(* &)", nil, []string{"ls", "ls &"}},
		{"Bash(*;)", nil, []string{"ls"}},
		{"Bash(npm start &)", []string{"npm start &"}, []string{"npm start"}},
		{"Bash(sleep * &)", nil, []string{"sleep 5"}},
		{"Bash(ls;)", []string{"ls;"}, []string{"ls", "echo $(ls)"}},
		{"Bash(a.c)", []string{"a.c"}, []string{"abc"}},
	})
}

func TestCommandRulesReadTheWordsWhateverTheirSpelling(t *testing.T) {
	checkCommands(t, []commandCase{
		{"Bash(rm -rf /)", []string{
			"rm  -rf\t/", `"rm" -rf '/'`, `\rm -rf /`, "rm -rf \\\n/", "rm -rf / > /dev/null", "2>/dev/null rm -rf /",
			"rm -rf / 2>&1", "rm -rf / &>log", "rm -rf / # note", "rm -rf / <<<x", "$'rm' -rf /",
		}, []string{"rm -rf /tmp", `rm "-rf /"x`, "# rm -rf /", "echo '; rm -rf /'"}},
		{`Bash(git commit -m "wip *")`, []string{`git commit -m "wip x"`, "git commit -m 'wip x'"}, []string{"git commit -m x"}},
	})
}

func TestCommandRulesReachEverySubcommand(t *testing.T) {
	checkCommands(t, []commandCase{{"Bash(rm *)", []string{
		"cd /tmp && rm -f x", "true || rm x", "true; rm x", "echo x | rm x", "true |& rm x", "rm x & wait", "sleep 1 & rm x", "true\nrm x",
		"rm x &&", "echo a >&2&& rm x", "(rm x)", "((rm x); true)", "{ rm x; }", "! rm x",
		"for i in 1; do rm $i; done", "while rm x; do :; done", "if true; then rm x; elif rm y; then :; else :; fi",
		"case x in x) rm x;; esac", "case x in\n(x) rm x;;\nesac", "f() { rm x; }; f", "function f { rm x; }", "coproc rm x",
		"echo $(rm x)", `echo "$(rm x)"`, `echo "a $(echo "$(rm x)")"`, "echo `rm x`", "echo \"`rm x`\"", "echo `echo \\`rm x\\``",
		"X=$(rm x)", "echo ${X:-$(rm x)}", `echo "$(case x in x) rm x;; esac)"`, "a=($(rm x))", "cat <(rm x)", "tee >(rm x)", "echo > $(rm x)",
		"cat <<EOF\n$(rm x)\nEOF", "cat <<EOF\nx\nEOF\nrm x", "cat <<-'EOF'\nx\n\tEOF\nrm x",
		"echo $((1<<2))\nrm x", "((y = 1<<2))\nrm x", "echo $((1 + $(rm x)))", "echo $'it\\'s'; rm x", "echo a#b; rm x",
	}, []string{
		"echo rm x", "echo 'a; rm x'", `echo "a; rm x"`, "echo '$(rm x)'", `echo "\$(rm x)"`, "echo a\\;rm x", "echo $(date) rm x",
		"cat <<EOF\nrm x\nEOF", "cat <<'EOF'\n$(rm x)\nEOF", "a=(rm x)", "rm() { :; }", "rm () { :; }", "case x in rm) :;; esac",
		"case x in\na) :;;\nrm) :;;\nesac", "for rm in x; do :; done", "echo x > rm",
	}}})
}

func TestCommandRulesKeepTheirPlaceInHardScripts(t *testing.T) {
	checkCommands(t, []commandCase{{"Bash(rm *)", []string{
		"x=a; echo ${x% #*}; rm y",
		"while read -r line; do line=${line%% #*}; rm $line; done",
		"n=\"${f//'\"'/}\"; rm \"$n\"",
		"y=\"${a:-\"it's\"}\"; rm y",
		"echo ${x:1<<1}\nrm y",
		"a[1<<2]=3\nrm y",
		"echo $[1<<2]\nrm y",
		"keywords=(case esac if); rm y",
		"time { rm y; }",
		"time -p { rm y; }",
		"time ! rm y",
		"for i do rm $i; done",
		"if { true; } then rm y; fi",
		"while { true; } do rm y; break; done",
		"cat <<'END OF FILE'\nhi\nEND OF FILE\nrm y",
		"cat <<E\\ F\nhi\nE F\nrm y",
		"cat <<$'EOF'\nhi\nEOF\nrm y",
		"x=$(cat <<EOF\nhi\nEOF)\nrm y",
		"((true) # it's\nrm z)",
		"((2>/dev/null rm y); true)",
		"((rm>/dev/null); true)",
		"echo \"$((case))\"; echo 'a'; rm y",
		"x=\"$(case a in a) { echo; } esac)\"; echo 'b'; rm y",
		"echo \"`echo \\\"it's\\\"; rm y`\"",
		"if [[ -n a ]] then rm y; fi",
		"coproc N { rm y; }",
		"\"$(echo ${x%%)*}; rm y)\"",
		"rm x\n(",
		"echo a\nrm x\nfi",
		"time rm x",
		"export A=$(rm x)",
		"[[ -n $(rm x) ]]",
		"let \"a=$(rm x)\"",
		"time ! true\nif true; then rm y; fi",
		"time ! true\n! rm y",
		"time ! true\nfor f in a; do rm y; done",
		"if time ! true; then rm y; fi",
		"time -- rm y",
		"x=$((rm y esac",
		"done=$(( time do functionesac; rm y",
	}, []string{
		"case a in\n start|rm|stop) echo;;\nesac",
		"case a in (rm) :;; esac",
		"[[ a =~ ^(rm|b)$ ]]",
		"[[ -z rm && rm ]]",
		"echo $((rm * 2))",
		"((rm > 1))",
		"echo ${x:-a;rm y}",
		"rm ( ) { :; }",
	}}})
}

func TestARuleCopiedFromACommandMatchesIt(t *testing.T) {
	for _, command := range []string{
		"grep \"foo\\|bar\" f",
		"grep \"a\\.b\" f",
		"sed -i \"s/\\s*$//\" f",
		"kill $(pgrep \"x\")",
		"echo \"$(date \"+%F\")\"",
		"rm $'a'",
		"rm  a",
		"A=\"b c\" rm",
		"rm ${x:-\"a\"}",
		"ls > \"out 1\"",
		"ls | cat",
		"! ls",
		"ls # note",
	} {
		checkCommands(t, []commandCase{{"Bash(" + command + ")", []string{command}, []string{"ls", command + " more"}}})
	}
	for _, command := range []string{
		"grep \"foo\\|bar\" f",
		"grep \"a\\.b\" f",
		"kill $(pgrep \"x\")",
		"echo \"$(date \"+%F\")\"",
		"rm $'a'",
		"rm  a",
		"A=\"b c\" rm",
		"rm ${x:-\"a\"}",
	} {
		checkCommands(t, []commandCase{{"Bash(" + command + " *)", []string{command, command + " more"}, []string{"ls"}}})
	}
}

func TestCommandRulesReachWhatTheParserRefuses(t *testing.T) {
	// Bash runs this line and the parser refuses it.
	const refused = "op=+; n=$((1 $op 2)); "
	checkCommands(t, []commandCase{
		{"Bash(rm -rf $HOME)", []string{refused + "# don't stop\nrm -rf \"$HOME\""}, nil},
		{"Bash(git push * dev)", []string{refused + "# it's fine\ngit push origin \"dev\""}, nil},
		{"Bash(rm *)", []string{refused + "# it's\n\"rm\" y"}, nil},
		{"Bash(rm -rf /)", []string{
			refused + "cat <<EOF\nit's\nEOF\nrm -rf \"/\"", refused + "# it's\n\\rm -rf /", refused + "# a\\\nrm -rf /",
			refused + "rm -rf /", refused + "rm -rf / 2>/dev/null", refused + "rm -rf / # note", refused + "rm \\\n -rf /", refused + "r\\\nm -rf /",
			refused + `"rm" -rf '/'`, refused + "true;rm -rf /;true", refused + "echo $(rm -rf /)", "rm -rf /; " + refused,
		}, []string{refused + "rm -rf /tmp", refused + "ls"}},
		{"Bash(git push * main)", []string{
			refused + "git push o main 2>&1", refused + "git push ${r} main", refused + `git push "a;b" main`,
		}, []string{refused + "git push o dev"}},
		{"Bash(echo ${X} *)", []string{refused + "echo ${X} a"}, nil},
	})
}

func TestCommandRulesReadDeclarationsAsCommands(t *testing.T) {
	checkCommands(t, []commandCase{
		{`Bash(export A="b c")`, []string{`export A="b c"`, "export  A='b c' >x"}, []string{"export A=b"}},
		{`Bash(export A="b *")`, []string{`export A="b c"`}, nil},
		{"Bash(declare -x A)", []string{`declare "-x" A`}, nil},
		{"Bash(let *)", []string{"let x=1", `let "x = 1"`}, nil},
		{`Bash(time git commit -m "a b")`, []string{`time git commit -m "a b" >log`}, nil},
		{"Bash(time *)", []string{"time", "time -p ls", "time { ls; }"}, []string{"ls"}},
	})
}

func TestManyWrappersStayFastAndStillCount(t *testing.T) {
	start := time.Now()
	checkCommands(t, []commandCase{{"Bash(rm *)", []string{strings.Repeat("nohup ", 20000) + "rm x"}, nil}})
	if spent := time.Since(start); spent > time.Second {
		t.Errorf("20,000 wrappers took %v", spent)
	}
}

func TestCommandRulesLookThroughWrappers(t *testing.T) {
	checkCommands(t, []commandCase{
		{"Bash(rm *)", []string{
			"timeout 5 rm x", "timeout -s KILL -k 1 5 rm x", "timeout --signal=KILL 5 rm x", "timeout --signal KILL 5 rm x",
			"time rm x", "time -p rm x", "nice rm x", "nice -n 5 rm x", "nice -n5 rm x", "nice -5 rm x", "nohup rm x", "stdbuf -oL -e 0 rm x",
			"command rm x", "command -p rm x", "command -- rm x", "builtin rm x", "noglob rm x", "nohup nice rm x", "echo x | xargs rm",
			"echo x | xargs -n1 rm", "echo x | xargs -n 1 rm", "echo x | xargs -0I {} rm {}", "echo x | xargs --max-args 1 -- rm", "/usr/bin/xargs -r rm", "/usr/bin/env rm x", "/usr/bin/time -o out rm x", "/usr/bin/time -f %e rm x", "/usr/bin/env -P /bin rm x", "a[${#a[@]}]=/b rm x", "${BIN}/rm x", "/bin/rm x", "./rm x", "sudo_=1 ../bin/rm x",
			"FOO=bar rm -rf tmp/", "A=1 B+=2 C[0]=3 rm x", "env rm x", "env -i -u FOO BAR=1 rm x", "nohup env A=1 timeout 5 rm x",
		}, []string{
			"command -v rm", "command -V rm", "nocorrect rm x", "echo x | xargs -n 1 echo rm", "echo x | xargs -I rm echo", "/bin/rmdir x", "/rm/ls x", "ls /bin/rm", "a[${#a[@]}]=/bin/rm", "a[${b[0]}]+=/bin/rm", "$(dirname a/rm x)", "`ls bin/rm -d` y", "${X/a/rm }", "npx rm x", "docker exec c rm x", "find . -exec rm {} ;",
			"timeout", "timeout 5", "nice -n", "FOO=bar",
		}},
		{"Bash(nohup *)", []string{"nohup ls"}, []string{"ls"}},
		{"Bash(FOO=bar *)", []string{"FOO=bar ls"}, []string{"ls"}},
	})
}

func TestCommandRulesLeaveTheDocumentedOtherForms(t *testing.T) {
	checkCommands(t, []commandCase{
		{"Bash(rm *)", []string{"/bin/rm -rf build/", "if x; then /bin/rm y; fi fi"}, nil},
		{"Bash(/bin/rm *)", []string{"/bin/rm x"}, []string{"rm x", "/usr/bin/rm x"}},
		{"Bash(rm *)", nil, []string{"bash -c 'rm -rf build/'", "sh -c 'rm x'"}},
		{"Bash(git push *)", []string{"git push origin main"}, []string{"git -C . push origin main", "git -c push.default=current push origin main"}},
		{"Bash(npm test", nil, []string{"npm test"}},
	})
}

func TestTheBaseDenyCommandsAreRefused(t *testing.T) {
	for _, command := range content.BaseDeny().Commands {
		if _, denied := DeniedCommand([]string{"Bash(" + command + ")"}, "cd / && "+command, Dirs{}); !denied {
			t.Errorf("%q ran", command)
		}
	}
}
