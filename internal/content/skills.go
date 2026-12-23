package content

import (
	"bytes"
	"embed"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
	"text/template"
)

//go:embed skills/bushi-*
var skillFiles embed.FS

// Skill is one Bushi skill directory; Files holds paths relative to it, SKILL.md last so the entry point never lands before what it references.
type Skill struct {
	Name        string
	Description string
	Files       []SkillFile
}

type SkillFile struct {
	Path    string
	Content string
}

// Skills returns Bushi's skills, sorted by name, with thresholds and Claude Code's vocabulary rendered into every file.
func Skills(th Thresholds) ([]Skill, error) {
	return skills(th, Vocabulary{})
}

func skills(th Thresholds, v Vocabulary) ([]Skill, error) {
	dirs, err := fs.ReadDir(skillFiles, "skills")
	if err != nil {
		return nil, err
	}
	var out []Skill
	for _, d := range dirs {
		s, err := loadSkill(path.Join("skills", d.Name()), th, v)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func loadSkill(dir string, th Thresholds, v Vocabulary) (Skill, error) {
	s := Skill{Name: path.Base(dir)}
	var entry *SkillFile
	err := fs.WalkDir(skillFiles, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(skillFiles, p)
		if err != nil {
			return err
		}
		text, err := renderText(p, string(body), th, v)
		if err != nil {
			return err
		}
		f := SkillFile{Path: strings.TrimPrefix(p, dir+"/"), Content: text}
		if f.Path == "SKILL.md" {
			entry = &f
			return nil
		}
		s.Files = append(s.Files, f)
		return nil
	})
	if err != nil {
		return Skill{}, err
	}
	if entry == nil {
		return Skill{}, fs.ErrNotExist
	}
	sort.Slice(s.Files, func(i, j int) bool { return s.Files[i].Path < s.Files[j].Path })
	s.Files = append(s.Files, *entry)
	s.Description, err = frontmatterValue(entry.Content, "description")
	return s, err
}

func frontmatterValue(text, key string) (string, error) {
	for _, line := range strings.Split(text, "\n")[1:] {
		if line == "---" {
			break
		}
		if v, ok := strings.CutPrefix(line, key+": "); ok {
			if strings.HasPrefix(v, "\"") {
				return strconv.Unquote(v)
			}
			return v, nil
		}
	}
	return "", nil
}

func renderText(name, body string, th Thresholds, v Vocabulary) (string, error) {
	t, err := template.New(name).Option("missingkey=error").Parse(body)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, newTemplateData(th, v)); err != nil {
		return "", err
	}
	return b.String(), nil
}
