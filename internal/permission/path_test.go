package permission

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

// project returns directories where cwd holds a few files and links.
func project(t *testing.T) Dirs {
	t.Helper()
	root := t.TempDir()
	dirs := Dirs{Cwd: filepath.Join(root, "work"), Home: filepath.Join(root, "home"), Rules: filepath.Join(root, "agent")}
	for _, f := range []string{"work/plain.txt", "work/open.txt", "work/sub/plain.txt", "work/deep/vault/a", "home/.ssh/id", "home/real/key", "agent/x"} {
		path := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		"work/sub/link": "../plain.txt", "work/keys": "../home/.ssh", "work/dangling": "../home/.ssh/new",
		"home/alias": "real", "home/.ssh/out": "../real/none", "linkedwork": "work", "work/loop": "loop",
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	return dirs
}

func checkFiles(t *testing.T, dirs Dirs, tool string, rules []string, denied, allowed []string) {
	t.Helper()
	for want, paths := range map[bool][]string{true: denied, false: allowed} {
		for _, path := range paths {
			if rule, got := DeniedFile(rules, tool, path, dirs); got != want {
				t.Errorf("%s %s under %q: denied %v by %q, want %v", tool, path, rules, got, rule, want)
			}
		}
	}
}

func TestPathRulesFollowTheDocumentedPatterns(t *testing.T) {
	d := project(t)
	for _, c := range []struct {
		rule            string
		denied, allowed []string
	}{
		{"Read(.env)", []string{".env", "./a/b/.env", d.Cwd + "/.env", "a/../.env", ".ENV"}, []string{".env.local", "x.env", "../.env", d.Home + "/.env"}},
		{"Read(./.env)", []string{".env"}, []string{"env"}},
		{"Read(**/.env)", []string{".env", "a/b/.env"}, []string{"../.env"}},
		{"Read(//**/.env)", []string{".env", "../.env", "/etc/.env"}, []string{"/etc/env"}},
		{"Read(*.env)", []string{"x.env", "a/x.env"}, []string{"x.env2"}},
		{"Read(secrets/**)", []string{"secrets/a", "secrets/a/b", "x/secrets/a", "secrets"}, []string{"secretsx/a"}},
		{"Read(/data/**)", []string{d.Rules + "/data/x"}, []string{"data/x", "/data/x"}},
		{"Read(src/lib/**)", []string{"src/lib/a", "src/lib"}, []string{"x/src/lib/a", "src/a"}},
		{"Read(src/*)", []string{"src/a", "src/deep/a.ts"}, []string{"x/src/a", "src"}},
		{"Read(~/.ssh/**)", []string{d.Home + "/.ssh/id", "~/.ssh/id", d.Home + "/.ssh"}, []string{".ssh/id", d.Home + "/x/.ssh/id"}},
		{"Read(~/Documents/*.pdf)", []string{"~/Documents/a.pdf"}, []string{"~/Documents/x/a.pdf", "~/a.pdf"}},
		{"Read(~/x/*)", []string{"~/x/a"}, []string{"~/x"}},
		{"Read(//tmp/scratch.txt)", []string{"/tmp/scratch.txt"}, []string{"tmp/scratch.txt", "/x/tmp/scratch.txt"}},
		{"Read(**/secrets/*)", []string{"secrets/a", "x/secrets/a"}, []string{"secrets"}},
		{"Read(a/**/b)", []string{"a/b", "a/x/y/b"}, []string{"ab"}},
		{"Read(./Finance (2024)/**)", []string{"Finance (2024)/a"}, []string{"Finance 2024/a"}},
		{"Read(id_?[0-9])", []string{"id_a1"}, []string{"id_a", "id_/1"}},
		{"Read(build/)", []string{"build/a", "x/build/a"}, []string{"buildx"}},
		{"Read([z-a])", nil, []string{"z"}},
		{"Read(~/Safe/**)", []string{"~/SAFE/id", d.Home + "/safe/id"}, nil},
		{"Read(/data/x)", []string{d.Rules + "/Data/x"}, nil},
		{"Read(İstanbul.txt)", []string{"İstanbul.txt"}, nil},
		{"Read(~/İx/[A-C]*)", []string{"~/İx/b", "~/İX/B"}, []string{"~/İx/d"}},
		{"Read([A-z]*.txt)", []string{"_x.txt", "Bx.txt"}, []string{"1x.txt"}},
		{"Read([0-Z]x)", []string{"bx", "1x"}, []string{"_x"}},
		{"Read(**/**)", []string{"a", "a/b"}, nil},
		{"Read(~/safe/**/**)", []string{"~/safe/a/b"}, []string{"~/x"}},
		{"Read(!.env)", nil, []string{".env"}},
	} {
		checkFiles(t, d, "Read", []string{c.rule}, c.denied, c.allowed)
	}
}

func TestLaterNegationsCarveOutOfWorkingDirectoryRules(t *testing.T) {
	d := project(t)
	checkFiles(t, d, "Read", []string{"Read(*.env)", "Read(!sample.env)"}, []string{"x.env"}, []string{"sample.env", "a/sample.env"})
	checkFiles(t, d, "Read", []string{"Read(!sample.env)", "Read(*.env)"}, []string{"sample.env"}, nil)
	checkFiles(t, d, "Read", []string{"Read(secrets/**)", "Read(!secrets/public/**)"}, []string{"secrets/public/a"}, nil)
	checkFiles(t, d, "Read", []string{"Read(notes/*)", "Read(!notes/public/**)"}, []string{"notes/public/a"}, nil)
	checkFiles(t, d, "Read", []string{"Read(~/notes/**)", "Read(!~/notes/public/**)", "Read(!public)"}, []string{"~/notes/public/a"}, nil)
	checkFiles(t, d, "Edit", []string{"Edit(*.env)", "Read(!sample.env)"}, []string{"sample.env"}, nil)
}

func TestEachToolAnswersToItsRules(t *testing.T) {
	d := project(t)
	for _, tool := range []string{"Read", "Grep", "Glob", "LS"} {
		checkFiles(t, d, tool, []string{"Read(.env)"}, []string{".env"}, []string{"x"})
		checkFiles(t, d, tool, []string{"Edit(.env)", "Grep(.env)"}, nil, []string{".env"})
	}
	for _, tool := range []string{"Edit", "Write"} {
		checkFiles(t, d, tool, []string{"Read(.env)"}, []string{".env"}, []string{"x"})
		checkFiles(t, d, tool, []string{"Edit(.env)"}, []string{".env"}, []string{"x"})
		checkFiles(t, d, tool, []string{"Write(.env)"}, nil, []string{".env"})
		checkFiles(t, d, tool, []string{tool}, []string{"x"}, nil)
		checkFiles(t, d, tool, []string{tool + "(*)"}, []string{"x"}, nil)
	}
	checkFiles(t, d, "Write", []string{"Bash(x)", "Bash"}, nil, []string{"x"})
}

func TestPathRulesFollowSymlinks(t *testing.T) {
	d := project(t)
	checkFiles(t, d, "Read", []string{"Read(~/.ssh/**)"}, []string{"keys/id", "keys/none/yet", "dangling"}, []string{"plain.txt", "loop"})
	checkFiles(t, d, "Read", []string{"Read(plain.txt)"}, []string{"sub/link"}, nil)
	checkFiles(t, d, "Read", []string{"Read(keys/id)"}, []string{"keys/id"}, nil)
	checkFiles(t, d, "Read", []string{"Read(~/alias/**)"}, []string{"~/alias/key", "~/real/key"}, nil)
	checkFiles(t, d, "Edit", []string{"Edit(~/real/**)"}, []string{"keys/../real/new", "keys/out"}, nil)
	linked := d
	linked.Cwd = filepath.Join(filepath.Dir(d.Cwd), "linkedwork")
	checkFiles(t, linked, "Read", []string{"Read(.env)"}, []string{".env", d.Cwd + "/.env"}, nil)
}

func TestTheBaseDenyPathsAreRefused(t *testing.T) {
	d := project(t)
	var rules []string
	for _, path := range content.BaseDeny().Paths {
		rules = append(rules, "Read("+path+")")
	}
	checkFiles(t, d, "Read", rules, []string{
		".env", "a/.env.local", "~/.ssh/id", "~/.credentials/x", "~/Library/Keychains/login", "~/.aws/credentials",
		"~/.config/gh/hosts.yml", "a/b.pem", "b.key", "a/secrets/b",
	}, []string{"env", "~/.aws/config", "keys.txt", "secrets.go"})
}

func TestPathRulesReachTheFilesOfACommand(t *testing.T) {
	d := project(t)
	rules := []string{"Read(plain.txt)", "Edit(locked.txt)", "Read(vault/**)", "Read(~/.ssh/**)"}
	for want, commands := range map[bool][]string{
		true: {
			"cat plain.txt", "head -n 1 plain.txt", "tail -1 plain.txt", "cat -n -- plain.txt", "cat open.txt plain.txt", `cat "plain".txt`,
			"sed -n 1p plain.txt", "sed -n -f plain.txt open.txt", "grep x plain.txt", "grep -f plain.txt open.txt", "grep -e x plain.txt", "awk 1 plain.txt",
			"wc < plain.txt", "sort plain.txt | uniq", "diff open.txt plain.txt", "cp plain.txt copy", "timeout 5 cat plain.txt", "A=1 cat plain.txt",
			`echo "$(cat plain.txt)"`, "for i in 1; do cat plain.txt; done", "f=plain.txt; cat $f", `f="plain.txt"; cat "${f}"`,
			"cat sub/../plain.txt", "cat " + d.Cwd + "/plain.txt", "cat sub/link", "cd sub && cat ../plain.txt", "cd sub; cat plain.txt",
			"cd deep && cd vault && cat a", "cd sub && cat < ../plain.txt", "cd sub && echo x > ../locked.txt", "cat deep/vault/a", "ls deep/vault", "grep -r x deep/vault", "find deep/vault -name a",
			"cat ~/.ssh/id", "cat $HOME/.ssh/id", "cat keys/id",
			`cat "$PWD/plain.txt"`, "cat ${PWD}/plain.txt", `cat "$(pwd)/plain.txt"`, "cd deep && cat $PWD/vault/a", "export f=plain.txt; cat $f", "echo x >& locked.txt",
			"grep -epat plain.txt", "grep -rfplain.txt open.txt", "grep -A 3 x plain.txt", "rg --files plain.txt", "jq -e . plain.txt", "awk -F : 1 plain.txt", "jq --arg a b . plain.txt",
			"sed -i s/x/y/ plain.txt", "sed -i.bak s/x/y/ plain.txt", "sed -i '' s/x/y/ plain.txt", "sed -i -- s/x/y/ plain.txt",
			"sed s/x/y/ locked.txt -i", "sed s/x/y/ locked.txt --in-place=.bak", "sed -i -- s/x/y/ locked.txt",
			"echo x > locked.txt", "echo x >> locked.txt", "echo x &> locked.txt", "echo x | tee -a locked.txt", "sed -i.bak s/x/x/ locked.txt",
			"sed -Ei s/x/x/ locked.txt", "touch locked.txt", "rm -f locked.txt", "mv x locked.txt", "cp open.txt locked.txt", "mkdir locked.txt",
		},
		false: {
			"cat open.txt", "echo plain.txt", "echo x >> plain.txt", "cat locked.txt", "sed -n 1p locked.txt", "cp open.txt plain.txt", "grep plain.txt open.txt",
			"find . -name plain.txt", "grep -r x .", "sh -c 'cat plain.txt'", "/bin/cat plain.txt", "python3 plain.txt", "echo x 2>&1", "grep -A 3 plain.txt open.txt", "jq -e plain.txt open.txt", "grep -e plain.txt open.txt", "jq --arg a plain.txt . open.txt", "awk -F plain.txt 1 open.txt", "sed -i -f locked.txt open.txt", "cat <<EOF\nplain.txt\nEOF",
			"cat <<< plain.txt", "echo a; cat", "cd; ls",
		},
	} {
		for _, command := range commands {
			if rule, got := DeniedCommand(rules, command, d); got != want {
				t.Errorf("%q: denied %v by %q, want %v", command, got, rule, want)
			}
		}
	}
}

func TestToolRulesNameToolsAndServers(t *testing.T) {
	for _, c := range []struct {
		rule            string
		denied, allowed []string
	}{
		{"WebSearch", []string{"WebSearch"}, []string{"WebFetch"}},
		{"WebSearch(*)", []string{"WebSearch"}, nil},
		{"*", []string{"Read", "mcp__a__b"}, nil},
		{"mcp__*", []string{"mcp__a__b"}, []string{"Read"}},
		{"mcp__puppeteer", []string{"mcp__puppeteer__go", "mcp__puppeteer__v2__go"}, []string{"mcp__puppeteer2__go", "mcp__x__puppeteer"}},
		{"mcp__puppeteer__*", []string{"mcp__puppeteer__go"}, []string{"mcp__puppeteer2__go"}},
		{"mcp__github__get_*", []string{"mcp__github__get_x"}, []string{"mcp__github__set_x"}},
		{"mcp__a__b", []string{"mcp__a__b"}, []string{"mcp__a__bc"}},
		{"mcp__a__b(*)", nil, []string{"mcp__a__b"}},
		{"Read(x)", nil, []string{"Read"}},
	} {
		for want, tools := range map[bool][]string{true: c.denied, false: c.allowed} {
			for _, tool := range tools {
				if _, got := DeniedTool([]string{c.rule}, tool); got != want {
					t.Errorf("%s on %s: denied %v, want %v", c.rule, tool, got, want)
				}
			}
		}
	}
}

func TestDomainRulesFollowTheDocumentedWildcards(t *testing.T) {
	for _, c := range []struct {
		rule            string
		denied, allowed []string
	}{
		{"WebFetch", []string{"https://a.com"}, nil},
		{"WebFetch(domain:*)", []string{"https://a.com", "not a url"}, nil},
		{"WebFetch(domain:Example.com.)", []string{"https://example.com/x", "http://EXAMPLE.com.:80", "https://example.com/50%-off", "https://example.com#50%", "https:example.com", "https://example%2ecom/", "https://exam\nple.com/a\nb", "example.com/login?next=https://b.com", "example.com:80/x", "https:///example.com", "example.com/x", "https://u:p@example.com", `https://example.com\@b.com`}, []string{"https://api.example.com", "https://b.com/example.com", "https://example.com@b.com", "https://b.com/?u=https://example.com"}},
		{"WebFetch(domain:*.example.com)", []string{"https://api.example.com", "https://a.b.example.com"}, []string{"https://example.com", "https://badexample.com"}},
		{"WebFetch(domain:example.*)", []string{"https://example.org"}, []string{"https://example.evil.com"}},
		{"WebFetch(https://a.com)", nil, []string{"https://a.com"}},
		{"WebSearch", nil, []string{"https://a.com"}},
	} {
		for want, addresses := range map[bool][]string{true: c.denied, false: c.allowed} {
			for _, address := range addresses {
				if _, got := DeniedURL([]string{c.rule}, address); got != want {
					t.Errorf("%s on %s: denied %v, want %v", c.rule, address, got, want)
				}
			}
		}
	}
}

func TestAllowRulesForFiles(t *testing.T) {
	d := project(t)
	for _, c := range []struct {
		tool           string
		rules          []string
		allowed, asked []string
	}{
		{"Edit", []string{"Edit(src/**)"}, []string{"src/a", "src/deep/a", d.Cwd + "/src/a"}, []string{"x/src/a", "srcx/a", "SRC/a", "src/../a", "../src/a"}},
		{"Edit", []string{"Edit(**/src/**)"}, []string{"src/a", "x/src/a"}, []string{"../src/a"}},
		{"Edit", []string{"Edit(src/*)"}, []string{"src/a", "src/deep/a"}, []string{"src"}},
		{"Edit", []string{"Edit(a.txt)"}, []string{"a.txt", "x/a.txt"}, []string{"b.txt", "a.txt.sh"}},
		{"Write", []string{"Edit(/data/**)"}, []string{d.Rules + "/data/x"}, []string{"data/x"}},
		{"Write", []string{"Edit(~/notes/**)"}, []string{"~/notes/x", d.Home + "/notes/x"}, []string{"~/x"}},
		{"Write", []string{"Edit(//opt/x/**)"}, []string{"/opt/x/a"}, []string{"/opt/a"}},
		{"Edit", []string{"Edit(a[!b]c)"}, []string{"axc"}, []string{"abc", "a/c"}},
		{"Edit", []string{"Edit(a[b-d_.]c)"}, []string{"abc", "a_c", "a.c"}, []string{"aac", "a/c"}},
		// Classes read differently here and in git, and patterns git cannot use.
		{"Edit", []string{"Edit(a[!-_]b)", "Edit(a[!]x]b)", "Edit(a[.-9]b)", "Edit(a[\\d]b)", "Edit(a[\\S]b)", "Edit(v[[:digit:]][0-9].txt)", "Edit([abc)", "Edit(foo\\)", "Edit(foo\\/x)"},
			nil, []string{"a-b", "aqx]b", "a/b", "a5b", "v5.txt", "v55.txt", "[abc", "foo\\", "foo\\/x"}},
		{"Edit", []string{"Edit(*)"}, []string{"a", "x/a"}, []string{"../a", "~/a"}},
		{"Write", []string{"Write(*)"}, []string{"a", "x/a"}, []string{"../a"}},
		{"Edit", []string{"Edit"}, []string{"a", "/etc/x"}, nil},
		{"Read", []string{"Read(sub/**)", "Read(**)"}, []string{"sub/plain.txt", "."}, []string{"../x"}},
		{"Grep", []string{"Read(sub/**)"}, []string{"sub", "sub/plain.txt"}, []string{"."}},
		{"Glob", []string{"Read"}, []string{"/etc"}, nil},
		// Rules that approve nothing here.
		{"Edit", []string{"Read(**)", "Write(src/**)", "Write", "Edit(!src/**)", "Edit()", "E*", "Edit([z-a])"}, nil, []string{"src/a", "[z-a]"}},
		{"Read", []string{"Edit(**)", "Grep"}, nil, []string{"a"}},
		// A link counts for the name asked for and for the file it leads to.
		{"Edit", []string{"Edit(keys/**)", "Edit(sub/**)"}, nil, []string{"keys/id", "keys/../x", "sub/link"}},
		{"Edit", []string{"Edit(sub/**)", "Edit(plain.txt)"}, []string{"sub/link"}, nil},
		{"Edit", []string{"Edit(~/alias/**)"}, nil, []string{"~/alias/key"}},
		{"Edit", []string{"Edit(//" + strings.TrimPrefix(d.Cwd, "/") + "/keys/**)"}, nil, []string{"keys/id"}},
	} {
		for want, paths := range map[bool][]string{true: c.allowed, false: c.asked} {
			for _, path := range paths {
				if got := AllowedFile(c.rules, c.tool, path, d); got != want {
					t.Errorf("%s %s under %q: allowed %v, want %v", c.tool, path, c.rules, got, want)
				}
			}
		}
	}
	d.Cwd = filepath.Join(filepath.Dir(d.Cwd), "linkedwork")
	if !AllowedFile([]string{"Edit(src/**)"}, "Edit", "src/a", d) {
		t.Error("a session opened through a link is asked about its own files")
	}
}

func TestAllowRulesForToolsAndAddresses(t *testing.T) {
	for _, c := range []struct {
		rule           string
		allowed, asked []string
	}{
		{"WebSearch", []string{"WebSearch"}, []string{"WebFetch", "WebSearchX"}},
		{"WebSearch(*)", []string{"WebSearch"}, nil},
		{"WebSearch(x)", nil, []string{"WebSearch"}},
		{"*", nil, []string{"WebSearch", "mcp__a__b"}},
		{"Web*", nil, []string{"WebSearch"}},
		{"mcp__*", nil, []string{"mcp__a__b"}},
		{"mcp__a*__b", nil, []string{"mcp__a__b"}},
		{"mcp__a", []string{"mcp__a__b"}, []string{"mcp__ab__c", "mcp__a__v2__b", "mcp__a___b"}},
		{"mcp__a__*", []string{"mcp__a__b", "mcp__a__v2__b"}, []string{"mcp__ab__c"}},
		{"mcp__a__get_*", []string{"mcp__a__get_x"}, []string{"mcp__a__set_x"}},
		{"mcp__a__b", []string{"mcp__a__b"}, []string{"mcp__a__bc"}},
		{"mcp__a__b(*)", nil, []string{"mcp__a__b"}},
	} {
		for want, tools := range map[bool][]string{true: c.allowed, false: c.asked} {
			for _, tool := range tools {
				if got := AllowedTool([]string{c.rule}, tool); got != want {
					t.Errorf("%s under %s: allowed %v, want %v", tool, c.rule, got, want)
				}
			}
		}
	}
	for _, c := range []struct {
		rule           string
		allowed, asked []string
	}{
		{"WebFetch(domain:good.com)", []string{"https://good.com", "http://GOOD.com./x?y#z", "https://good.com:8443/x"}, []string{
			"https://api.good.com", "https://evil.com", "https://good.com@evil.com", "https://evil.com\\@good.com", "https://evil.com#@good.com", "https://x@good.com",
			"https:good.com", "good.com", "file:///good.com", "ftp://good.com", "https://good.com%2eevil.com", "https://ev\til.com/", "https://good.com\n.evil.com", "",
		}},
		{"WebFetch(domain:*.good.com)", []string{"https://a.b.good.com"}, []string{"https://good.com", "https://evilgood.com"}},
		{"WebFetch(domain:*)", []string{"https://any.org"}, []string{"file:///etc/passwd", "/etc/passwd"}},
		{"WebFetch", []string{"https://any.org", "any.org"}, nil},
		{"WebFetch(good.com)", nil, []string{"https://good.com"}},
	} {
		for want, addresses := range map[bool][]string{true: c.allowed, false: c.asked} {
			for _, address := range addresses {
				if got := AllowedURL([]string{c.rule}, address); got != want {
					t.Errorf("%q under %s: allowed %v, want %v", address, c.rule, got, want)
				}
			}
		}
	}
}
