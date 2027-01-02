package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Document 是一份配置文件和用户对它的补丁，例如 default.yaml 和 default.custom.yaml。
//
// 补丁文件由用户手写，只改对应的行，保留注释和其他内容。遇到无法可靠识别的写法时不修改。
type Document struct {
	base *yaml.Node
	text string
	// patch 是 text 中的 patch 部分，没有时为 nil。
	patch *yaml.Node
}

// LoadDocument 读取配置文件和补丁文件，不存在的文件当作空文件。
func LoadDocument(base, custom string) (*Document, error) {
	document := &Document{}
	data, err := readFile(base)
	if err != nil {
		return nil, err
	}
	if document.base, err = parse(data); err != nil {
		return nil, fmt.Errorf("%s 格式错误：%w", base, err)
	}
	if data, err = readFile(custom); err != nil {
		return nil, err
	}
	if err := document.setText(string(data)); err != nil {
		return nil, fmt.Errorf("%s：%w", custom, err)
	}
	return document, nil
}

// Text 返回补丁文件现在的内容。
func (d *Document) Text() string { return d.text }

func readFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// Get 返回一项设置。没有写明时返回空文字，写法无法识别时第二个返回值为 false。
func (d *Document) Get(path string) (string, bool) {
	if d.isOverlapped(path) {
		return "", false
	}
	node := child(d.patch, path)
	if node == nil {
		if node = find(d.base, path); node == nil {
			return "", true
		}
	}
	return scalar(node)
}

// IsCustom 判断补丁文件是否改过这一项，包括无法识别的写法。
func (d *Document) IsCustom(path string) bool {
	return child(d.patch, path) != nil || d.isOverlapped(path)
}

// SetClassifiers 打开或关闭数字后的量词优先。
func (d *Document) SetClassifiers(isOn bool) error {
	if isOn {
		return d.Set(ClassifierPath, classifiers)
	}
	return d.Set(ClassifierPath, "")
}

// isOverlapped 判断是否用其他写法改过同一项，例如整段替换 translator，或 translator/+。
func (d *Document) isOverlapped(path string) bool {
	for i := 0; d.patch != nil && i < len(d.patch.Content); i += 2 {
		key := d.patch.Content[i].Value
		target := strings.TrimSuffix(strings.TrimSuffix(key, "/+"), "/=")
		if key != path && (target == path || strings.HasPrefix(path, target+"/") || strings.HasPrefix(target, path+"/")) {
			return true
		}
	}
	return false
}

// algebra 返回拼写规则列表，第二个返回值表示它写在补丁文件中。写法无法识别时返回 nil。
func (d *Document) algebra() (*yaml.Node, bool) {
	if d.isOverlapped(algebraPath) {
		return nil, false
	}
	node, isCustom := child(d.patch, algebraPath), true
	if node == nil {
		node, isCustom = find(d.base, algebraPath), false
	}
	if node == nil || node.Kind != yaml.MappingNode || len(node.Content) != 2 {
		return nil, false
	}
	list := child(node, "__patch")
	if list == nil || list.Kind != yaml.SequenceNode || list.Style&yaml.FlowStyle != 0 || len(list.Content) == 0 {
		return nil, false
	}
	for _, item := range list.Content {
		if item.Kind != yaml.ScalarNode {
			return nil, false
		}
	}
	return list, isCustom
}

func indexOf(list *yaml.Node, value string) int {
	return slices.IndexFunc(list.Content, func(item *yaml.Node) bool { return item.Value == value })
}

var listItem = regexp.MustCompile(`^(\s*)-`)

// setFuzzy 打开或关闭一组模糊音。万象的模板把没有启用的规则写成注释，所以优先增删注释符号。
func (d *Document) setFuzzy(name string, isOn bool) error {
	list, isCustom := d.algebra()
	if list == nil {
		return errors.New("无法识别的写法")
	}
	rule := fuzzyPrefix + name
	index := indexOf(list, rule)
	if isOn == (index >= 0) {
		return nil
	}
	if !isCustom {
		if err := d.copyAlgebra(list); err != nil {
			return err
		}
		return d.setFuzzy(name, isOn)
	}
	lines := strings.Split(d.text, "\n")
	if !isOn {
		if len(list.Content) == 1 {
			return errors.New("没有其他拼写规则")
		}
		row := list.Content[index].Line - 1
		lines[row] = listItem.ReplaceAllString(lines[row], "$1#-")
		if err := d.setText(strings.Join(lines, "\n")); err != nil {
			return err
		}
		// 同一条规则可能写了多次。
		return d.setFuzzy(name, isOn)
	}
	// 模糊音必须排在全拼等基础规则之前。
	last := list.Content[0]
	for _, item := range list.Content {
		if last = item; strings.Contains(item.Value, ":/base/") {
			break
		}
	}
	indent := strings.Repeat(" ", list.Column-1)
	commented := regexp.MustCompile(`^\s*#\s*-\s*(` + regexp.QuoteMeta(rule) + `\s*(?:#.*)?)$`)
	for row := last.Line - 2; row >= 0 && !strings.HasPrefix(strings.TrimSpace(lines[row]), "__patch:"); row-- {
		if match := commented.FindStringSubmatch(lines[row]); match != nil {
			lines[row] = indent + "- " + match[1]
			return d.setText(strings.Join(lines, "\n"))
		}
	}
	return d.setText(strings.Join(slices.Insert(lines, list.Content[0].Line-1, indent+"- "+rule+d.lineEnd()), "\n"))
}

// Rule 返回拼写规则中以 prefix 开头的一条，只在 names 中查找。例如 base/ 返回“全拼”或双拼方案的名称。
func (d *Document) Rule(prefix string, names []string) (string, bool) {
	list, _ := d.algebra()
	if list == nil {
		return "", false
	}
	for _, item := range list.Content {
		if name, ok := strings.CutPrefix(item.Value, rulePrefix+prefix); ok && slices.Contains(names, name) {
			return name, true
		}
	}
	return "", false
}

// SetRule 把 Rule 找到的那一条换成 name，其他规则和顺序不变。
func (d *Document) SetRule(prefix string, names []string, name string) error {
	current, ok := d.Rule(prefix, names)
	if !ok {
		return errors.New("无法识别的写法")
	}
	if current == name {
		return nil
	}
	list, isCustom := d.algebra()
	if !isCustom {
		if err := d.copyAlgebra(list); err != nil {
			return err
		}
		list, _ = d.algebra()
	}
	node := list.Content[indexOf(list, rulePrefix+prefix+current)]
	return d.replace(node, rulePrefix+prefix+name)
}

// copyAlgebra 把方案自带的拼写规则写进补丁文件，之后才能逐行修改。
func (d *Document) copyAlgebra(list *yaml.Node) error {
	lines := []string{algebraPath + ":", "  __patch:"}
	for _, item := range list.Content {
		lines = append(lines, "    - "+quote(item.Value))
	}
	return d.insert(lines...)
}

// Set 修改补丁文件中的一项，没有时添加。
func (d *Document) Set(path, value string) error {
	node := child(d.patch, path)
	if node == nil {
		return d.insert(path + ": " + quote(value))
	}
	return d.replace(node, value)
}

// replace 修改一个取值，同一行的注释等内容不变。
func (d *Document) replace(node *yaml.Node, value string) error {
	lines := strings.Split(d.text, "\n")
	line := []rune(lines[node.Line-1])
	start := node.Column - 1
	end := start + len([]rune(node.Value))
	if node.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
		end += 2
	}
	// 带转义、标签或跨行的写法对不上，不修改。
	if start < 0 || end > len(line) || !strings.Contains(string(line[start:end]), node.Value) {
		return errors.New("无法识别的写法")
	}
	lines[node.Line-1] = string(line[:start]) + quote(value) + string(line[end:])
	return d.setText(strings.Join(lines, "\n"))
}

// insert 在 patch 的开头添加几行。
func (d *Document) insert(added ...string) error {
	lines := strings.Split(d.text, "\n")
	root, err := parse([]byte(d.text))
	if err != nil {
		return err
	}
	row := -1
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "patch" {
			row = root.Content[i].Line
		}
	}
	if row < 0 {
		if lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		} else {
			lines[len(lines)-1] += d.lineEnd()
		}
		lines = append(lines, "patch:"+d.lineEnd(), "")
		row = len(lines) - 1
	}
	indent := "  "
	if d.patch != nil && len(d.patch.Content) > 0 {
		indent = strings.Repeat(" ", d.patch.Content[0].Column-1)
	}
	for i := range added {
		added[i] = indent + added[i] + d.lineEnd()
	}
	// patch 可能是最后一行，而且没有换行。
	if row == len(lines) {
		lines[row-1] += d.lineEnd()
		lines = append(lines, "")
	}
	return d.setText(strings.Join(slices.Insert(lines, row, added...), "\n"))
}

// lineEnd 沿用文件原有的换行方式。按 \n 拆分后，Windows 的换行会在行尾留下 \r。
func (d *Document) lineEnd() string {
	if strings.Contains(d.text, "\r\n") {
		return "\r"
	}
	return ""
}

func (d *Document) setText(text string) error {
	root, err := parse([]byte(text))
	if err != nil {
		return fmt.Errorf("格式错误：%w", err)
	}
	patch := child(root, "patch")
	if patch != nil && patch.Kind == yaml.ScalarNode && patch.Tag == "!!null" {
		patch = nil
	}
	if patch != nil && (patch.Kind != yaml.MappingNode || patch.Style&yaml.FlowStyle != 0) {
		return errors.New("patch 的写法无法识别")
	}
	d.text, d.patch = text, patch
	return nil
}

var plain = regexp.MustCompile(`^[\p{Han}A-Za-z0-9/_:]*[\p{Han}A-Za-z0-9/_]$`)

func quote(value string) string {
	if plain.MatchString(value) {
		return value
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

// parse 返回最外层的映射，内容为空时返回空映射。
func parse(data []byte) (*yaml.Node, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if len(document.Content) == 0 || document.Content[0].Tag == "!!null" {
		return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}, nil
	}
	if document.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("最外层不是映射")
	}
	return document.Content[0], nil
}

func scalar(node *yaml.Node) (string, bool) {
	if node == nil || node.Kind != yaml.ScalarNode || node.Tag == "!!null" {
		return "", false
	}
	return node.Value, true
}

func child(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func setChild(node *yaml.Node, key string, value *yaml.Node) *yaml.Node {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			node.Content[i+1] = value
			return value
		}
	}
	node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
	return value
}

// find 按 Rime 的路径写法查找，列表中的第几项写成 @0。
func find(node *yaml.Node, path string) *yaml.Node {
	for part := range strings.SplitSeq(path, "/") {
		if node != nil && node.Kind == yaml.SequenceNode {
			index, err := strconv.Atoi(strings.TrimPrefix(part, "@"))
			if err != nil || index < 0 || index >= len(node.Content) {
				return nil
			}
			node = node.Content[index]
			continue
		}
		node = child(node, part)
	}
	return node
}
