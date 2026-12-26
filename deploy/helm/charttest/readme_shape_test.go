package charttest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	headingLine  = regexp.MustCompile(`^(#+) `)
	numberedLine = regexp.MustCompile(`^\d+\. `)
)

// shapeOf 一份 README 的骨架：每一行是什么（几级标题、表格的一行、列表的一条、一段话、一个代码块），不看写了什么
func shapeOf(content string) (shape []string, lines []int) {
	inCode := false
	for i, line := range strings.Split(content, "\n") {
		kind := "一段话"
		heading := headingLine.FindStringSubmatch(line)
		switch {
		case strings.HasPrefix(line, "```"):
			inCode = !inCode
			if !inCode {
				continue
			}
			kind = "代码块 " + strings.TrimPrefix(line, "```")
		case inCode, line == "":
			continue
		case heading != nil:
			kind = fmt.Sprintf("%d 级标题", len(heading[1]))
		case strings.HasPrefix(line, "|"):
			kind = fmt.Sprintf("%d 列的表格行", strings.Count(line, "|")-1)
		case strings.HasPrefix(line, "- "):
			kind = "列表"
		case numberedLine.MatchString(line):
			kind = "编号的一条"
		}
		shape, lines = append(shape, kind), append(lines, i+1)
	}
	return shape, lines
}

// 三种语言说的是同一件事：标题、段落、表格的行、代码块一一对应。改了一份忘了另外两份时，从哪一行起对不上说得出来
func TestREADME_SameShapeInEveryLanguage(t *testing.T) {
	var first []string
	var firstLines []int
	for _, path := range readmes {
		content, err := os.ReadFile(filepath.Join(repoRoot, path))
		if err != nil {
			t.Fatal(err)
		}
		shape, lines := shapeOf(string(content))
		if first == nil {
			first, firstLines = shape, lines
			continue
		}
		for i := range max(len(first), len(shape)) {
			if i >= len(first) || i >= len(shape) {
				t.Errorf("%s 有 %d 段，%s 有 %d 段", readmes[0], len(first), path, len(shape))
				break
			}
			if first[i] != shape[i] {
				t.Errorf("从这里起对不上：%s 第 %d 行是%s，%s 第 %d 行是%s", readmes[0], firstLines[i], first[i], path, lines[i], shape[i])
				break
			}
		}
	}
}

var (
	anyHeading   = regexp.MustCompile(`(?m)^#+ (.+)$`)
	anchorLink   = regexp.MustCompile(`\]\(#([^)]+)\)`)
	notInAnchors = regexp.MustCompile(`[^\p{L}\p{N}_ -]`)
)

// 页内的链接都有对应的标题（GitHub 的做法：转小写、去掉标点、空格换成 -）
func TestREADME_AnchorsExist(t *testing.T) {
	for _, path := range readmes {
		content, err := os.ReadFile(filepath.Join(repoRoot, path))
		if err != nil {
			t.Fatal(err)
		}
		anchors := map[string]bool{}
		for _, m := range anyHeading.FindAllStringSubmatch(string(content), -1) {
			anchors[strings.ReplaceAll(notInAnchors.ReplaceAllString(strings.ToLower(m[1]), ""), " ", "-")] = true
		}
		for _, m := range anchorLink.FindAllStringSubmatch(string(content), -1) {
			if !anchors[m[1]] {
				t.Errorf("%s 链接到 #%s，没有这个标题", path, m[1])
			}
		}
	}
}
