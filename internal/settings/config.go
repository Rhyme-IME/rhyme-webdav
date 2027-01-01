package settings

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	schemaFile        = "wanxiang.schema.yaml"
	customFile        = "wanxiang.custom.yaml"
	userFile          = "user.yaml"
	defaultFile       = "default.yaml"
	defaultCustomFile = "default.custom.yaml"

	algebraPath = "speller/algebra"
	fuzzyPrefix = "wanxiang_algebra:/模糊音_"
	contextPath = "user_predict/max_context_length"
	mixedPath   = "wanxiang_mixedcode/tag"
)

// ErrNotInstalled 表示本机没有万象标准版，不需要同步设置。
var ErrNotInstalled = errors.New("没有安装万象拼音标准版")

// Config 是本机的万象设置。
//
// 写在方案里的设置读写 wanxiang.custom.yaml，只改对应的行，保留用户的注释和其他内容。
// 在状态面板中切换的开关读写 user.yaml，这个文件由 librime 生成，没有注释。
// 遇到无法可靠修改的写法时，不返回该项设置，也就不参与同步。
type Config struct {
	schema, base, baseCustom *yaml.Node

	custom string
	// patch 是 custom 中的 patch 部分，没有时为 nil。
	patch *yaml.Node

	user        *yaml.Node
	userChanged bool
}

// Load 读取用户目录中的设置。
func Load(directory string) (*Config, error) {
	read := func(name string) ([]byte, error) {
		data, err := os.ReadFile(filepath.Join(directory, name))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return data, err
	}
	schema, err := read(schemaFile)
	if err != nil {
		return nil, err
	}
	if schema == nil {
		return nil, ErrNotInstalled
	}
	config := &Config{}
	if config.schema, err = parse(schema); err != nil {
		return nil, fmt.Errorf("%s 格式错误：%w", schemaFile, err)
	}
	for name, target := range map[string]**yaml.Node{defaultFile: &config.base, defaultCustomFile: &config.baseCustom, userFile: &config.user} {
		data, err := read(name)
		if err != nil {
			return nil, err
		}
		if *target, err = parse(data); err != nil {
			return nil, fmt.Errorf("%s 格式错误：%w", name, err)
		}
	}
	custom, err := read(customFile)
	if err != nil {
		return nil, err
	}
	if err := config.setCustom(string(custom)); err != nil {
		return nil, fmt.Errorf("%s：%w", customFile, err)
	}
	return config, nil
}

// Values 返回本机能够同步的设置。
func (c *Config) Values() Values {
	result := Values{}
	for key, option := range options {
		if value, ok := option.read(c); ok && option.valid(value) {
			result[key] = value
		}
	}
	return result
}

// Accepts 判断其他设备的取值能否在电脑上使用。
func Accepts(key, value string) bool {
	option, ok := options[key]
	return ok && option.valid(value)
}

// Apply 修改设置，返回需要写入的文件。修改后重新读取一遍，结果不符时不返回任何文件。
func (c *Config) Apply(changes Values) (map[string][]byte, error) {
	before := c.custom
	want := c.Values()
	for _, key := range slices.Sorted(maps.Keys(changes)) {
		if _, ok := want[key]; !ok || !Accepts(key, changes[key]) {
			return nil, fmt.Errorf("无法修改设置 %s", key)
		}
		if err := options[key].write(c, changes[key]); err != nil {
			return nil, fmt.Errorf("修改设置 %s：%w", key, err)
		}
		want[key] = changes[key]
	}
	if !maps.Equal(c.Values(), want) {
		return nil, errors.New("修改后的设置与预期不符，没有写入")
	}
	files := map[string][]byte{}
	if c.custom != before {
		files[customFile] = []byte(c.custom)
	}
	if c.userChanged {
		var buffer bytes.Buffer
		encoder := yaml.NewEncoder(&buffer)
		encoder.SetIndent(2)
		if err := errors.Join(encoder.Encode(c.user), encoder.Close()); err != nil {
			return nil, err
		}
		files[userFile] = buffer.Bytes()
	}
	return files, nil
}

// option 说明一项设置在本机怎样读写。read 的第二个返回值为 false 时，该项不参与同步。
type option struct {
	read  func(*Config) (string, bool)
	write func(*Config, string) error
	valid func(string) bool
}

// options 的键是各设备共用的名称，rime-ios 的 WanxiangOptions 使用同样的名称和取值。
var options = func() map[string]option {
	result := map[string]option{
		"contextual_suggestions": patchFlag("translator/contextual_suggestions"),
		"completion":             patchFlag("translator/enable_completion"),
		"correction":             patchFlag("translator/enable_correction"),
		"fallback_reorder":       patchFlag("user_predict/enable_fallback_reorder"),
		"mixedcode_completion":   patchFlag("wanxiang_mixedcode/enable_completion"),
		"mixedcode":              {readMixed, writeMixed, isFlag},
		"max_context_length": {
			read: func(c *Config) (string, bool) {
				value, ok := c.lookup(contextPath)
				if value == "" {
					value = "8"
				}
				return value, ok
			},
			write: func(c *Config, value string) error { return c.setPatch(contextPath, value) },
			valid: inRange(1, 30),
		},
		"english_spacing": {
			read: func(c *Config) (string, bool) { return c.lookup("wanxiang_english/english_spacing") },
			write: func(c *Config, value string) error {
				return c.setPatch("wanxiang_english/english_spacing", value)
			},
			valid: oneOf("off", "smart", "before", "after"),
		},
		"english":         {readEnglish, writeEnglish, isFlag},
		"slash_commit":    {readSlash, writeSlash, isFlag},
		"page_size":       {readPageSize, func(c *Config, value string) error { return c.setPatch("menu/page_size", value) }, inRange(1, 10)},
		"emoji":           savedFlag("emoji"),
		"english_chinese": savedFlag("english_chinese"),
		"charset_filter":  savedFlag("charset_filter"),
		// 同组的选项互斥，librime 不会自动关闭其他项。
		"tone_display": {
			read: savedFlag("tone_display").read,
			write: func(c *Config, value string) error {
				if value == "true" {
					c.setSaved("full_pinyin", false)
				}
				c.setSaved("tone_display", value == "true")
				return nil
			},
			valid: isFlag,
		},
		"script":       savedChoice("s2s", "s2t", "s2hk", "s2tw"),
		"user_predict": savedChoice("off", "reorder", "post"),
	}
	for _, name := range []string{"z_zh", "c_ch", "s_sh", "nl", "hf", "rl", "ry", "kg", "en_eng", "in_ing"} {
		result["fuzzy/"+name] = option{
			read: func(c *Config) (string, bool) {
				list, _ := c.algebra()
				if list == nil {
					return "", false
				}
				return strconv.FormatBool(indexOf(list, fuzzyPrefix+name) >= 0), true
			},
			write: func(c *Config, value string) error { return c.setFuzzy(name, value == "true") },
			valid: isFlag,
		}
	}
	return result
}()

func oneOf(values ...string) func(string) bool {
	return func(value string) bool { return slices.Contains(values, value) }
}

var isFlag = oneOf("true", "false")

func inRange(low, high int) func(string) bool {
	return func(value string) bool {
		number, err := strconv.Atoi(value)
		return err == nil && number >= low && number <= high && strconv.Itoa(number) == value
	}
}

// patchFlag 是写在方案里的开关，方案中没有写明时为关闭。
func patchFlag(path string) option {
	return option{
		read: func(c *Config) (string, bool) {
			value, ok := c.lookup(path)
			if value == "" {
				value = "false"
			}
			return strings.ToLower(value), ok
		},
		write: func(c *Config, value string) error { return c.setPatch(path, value) },
		valid: isFlag,
	}
}

// savedFlag 是状态面板中的开关。
func savedFlag(name string) option {
	return option{
		read:  func(c *Config) (string, bool) { return strconv.FormatBool(c.saved(name)), true },
		write: func(c *Config, value string) error { c.setSaved(name, value == "true"); return nil },
		valid: isFlag,
	}
}

// savedChoice 是状态面板中的一组互斥选项，第一项是默认值。
func savedChoice(values ...string) option {
	name := func(value string) string {
		if strings.HasPrefix(value, "s2") {
			return value
		}
		return "user_predict_" + value
	}
	return option{
		read: func(c *Config) (string, bool) {
			for _, value := range values[1:] {
				if c.saved(name(value)) {
					return value, true
				}
			}
			return values[0], true
		},
		write: func(c *Config, value string) error {
			for _, other := range values {
				// 万象不记忆 s2s，其他几项都关闭时就是简体。
				if other != "s2s" {
					c.setSaved(name(other), other == value)
				}
			}
			return nil
		},
		valid: oneOf(values...),
	}
}

// englishPath 返回英文候选开关的位置。开关在列表中的序号可能随万象的版本变化，所以按名称查找。
func (c *Config) englishPath() (string, bool) {
	for i := 0; c.patch != nil && i < len(c.patch.Content); i += 2 {
		// “@last”一类的写法会改变序号。
		if rest, ok := strings.CutPrefix(c.patch.Content[i].Value, "switches/@"); ok && (rest == "" || rest[0] < '0' || rest[0] > '9') {
			return "", false
		}
	}
	list := find(c.schema, "switches")
	if list == nil || list.Kind != yaml.SequenceNode {
		return "", false
	}
	for i, item := range list.Content {
		if name := child(item, "name"); name != nil && name.Value == "english" {
			return fmt.Sprintf("switches/@%d/reset", i), true
		}
	}
	return "", false
}

func readEnglish(c *Config) (string, bool) {
	path, ok := c.englishPath()
	if !ok {
		return "", false
	}
	value, ok := c.lookup(path)
	return strconv.FormatBool(value == "1"), ok
}

func writeEnglish(c *Config, value string) error {
	path, _ := c.englishPath()
	if value == "true" {
		return c.setPatch(path, "1")
	}
	return c.setPatch(path, "0")
}

// 翻译器只处理带有指定标签的输入，换成不存在的标签就不再提供候选。写成其他标签时不参与同步。
func readMixed(c *Config) (string, bool) {
	tag, ok := c.lookup(mixedPath)
	return strconv.FormatBool(tag != "disabled"), ok && (tag == "" || tag == "abc" || tag == "disabled")
}

func writeMixed(c *Config, value string) error {
	if value == "true" {
		return c.setPatch(mixedPath, "abc")
	}
	return c.setPatch(mixedPath, "disabled")
}

// “/”不能作为编码的开头时，会直接上屏。
func readSlash(c *Config) (string, bool) {
	value, ok := c.lookup("speller/initials")
	return strconv.FormatBool(!strings.Contains(value, "/")), ok && value != ""
}

func writeSlash(c *Config, value string) error {
	initials, _ := c.lookup("speller/initials")
	initials = strings.ReplaceAll(initials, "/", "")
	if value == "false" {
		initials += "/"
	}
	return c.setPatch("speller/initials", initials)
}

// 方案没有写明候选数时，librime 使用 default.yaml 中的。
func readPageSize(c *Config) (string, bool) {
	value, ok := c.lookup("menu/page_size")
	if !ok || value != "" {
		return value, ok
	}
	for _, node := range []*yaml.Node{child(child(c.baseCustom, "patch"), "menu/page_size"), find(c.base, "menu/page_size")} {
		if value, ok := scalar(node); ok {
			return value, true
		}
	}
	return "", false
}

// lookup 返回一项方案设置。没有写明时返回空文字，写法无法识别时第二个返回值为 false。
func (c *Config) lookup(path string) (string, bool) {
	if c.isOverlapped(path) {
		return "", false
	}
	node := child(c.patch, path)
	if node == nil {
		if node = find(c.schema, path); node == nil {
			return "", true
		}
	}
	return scalar(node)
}

// isOverlapped 判断是否用其他写法改过同一项，例如整段替换 translator，或 translator/+。
func (c *Config) isOverlapped(path string) bool {
	for i := 0; c.patch != nil && i < len(c.patch.Content); i += 2 {
		key := c.patch.Content[i].Value
		target := strings.TrimSuffix(strings.TrimSuffix(key, "/+"), "/=")
		if key != path && (target == path || strings.HasPrefix(path, target+"/") || strings.HasPrefix(target, path+"/")) {
			return true
		}
	}
	return false
}

func (c *Config) saved(name string) bool {
	value, _ := scalar(find(c.user, "var/option/"+name))
	return strings.EqualFold(value, "true")
}

func (c *Config) setSaved(name string, isOn bool) {
	node := c.user
	for _, key := range []string{"var", "option"} {
		next := child(node, key)
		if next == nil || next.Kind != yaml.MappingNode {
			next = setChild(node, key, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"})
		}
		node = next
	}
	setChild(node, name, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(isOn)})
	c.userChanged = true
}

// algebra 返回拼写规则列表，第二个返回值表示它写在 wanxiang.custom.yaml 中。写法无法识别时返回 nil。
func (c *Config) algebra() (*yaml.Node, bool) {
	if c.isOverlapped(algebraPath) {
		return nil, false
	}
	node, isCustom := child(c.patch, algebraPath), true
	if node == nil {
		node, isCustom = find(c.schema, algebraPath), false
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
func (c *Config) setFuzzy(name string, isOn bool) error {
	list, isCustom := c.algebra()
	if list == nil {
		return errors.New("无法识别的写法")
	}
	rule := fuzzyPrefix + name
	index := indexOf(list, rule)
	if isOn == (index >= 0) {
		return nil
	}
	if !isCustom {
		lines := []string{algebraPath + ":", "  __patch:"}
		for _, item := range list.Content {
			lines = append(lines, "    - "+quote(item.Value))
		}
		if err := c.insert(lines...); err != nil {
			return err
		}
		return c.setFuzzy(name, isOn)
	}
	lines := strings.Split(c.custom, "\n")
	if !isOn {
		if len(list.Content) == 1 {
			return errors.New("没有其他拼写规则")
		}
		row := list.Content[index].Line - 1
		lines[row] = listItem.ReplaceAllString(lines[row], "$1#-")
		if err := c.setCustom(strings.Join(lines, "\n")); err != nil {
			return err
		}
		// 同一条规则可能写了多次。
		return c.setFuzzy(name, isOn)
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
			return c.setCustom(strings.Join(lines, "\n"))
		}
	}
	return c.setCustom(strings.Join(slices.Insert(lines, list.Content[0].Line-1, indent+"- "+rule+c.lineEnd()), "\n"))
}

// setPatch 修改 wanxiang.custom.yaml 中的一项，没有时添加。
func (c *Config) setPatch(path, value string) error {
	node := child(c.patch, path)
	if node == nil {
		return c.insert(path + ": " + quote(value))
	}
	lines := strings.Split(c.custom, "\n")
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
	return c.setCustom(strings.Join(lines, "\n"))
}

// insert 在 patch 的开头添加几行。
func (c *Config) insert(added ...string) error {
	lines := strings.Split(c.custom, "\n")
	root, err := parse([]byte(c.custom))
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
			lines[len(lines)-1] += c.lineEnd()
		}
		lines = append(lines, "patch:"+c.lineEnd(), "")
		row = len(lines) - 1
	}
	indent := "  "
	if c.patch != nil && len(c.patch.Content) > 0 {
		indent = strings.Repeat(" ", c.patch.Content[0].Column-1)
	}
	for i := range added {
		added[i] = indent + added[i] + c.lineEnd()
	}
	// patch 可能是最后一行，而且没有换行。
	if row == len(lines) {
		lines[row-1] += c.lineEnd()
		lines = append(lines, "")
	}
	return c.setCustom(strings.Join(slices.Insert(lines, row, added...), "\n"))
}

// lineEnd 沿用文件原有的换行方式。按 \n 拆分后，Windows 的换行会在行尾留下 \r。
func (c *Config) lineEnd() string {
	if strings.Contains(c.custom, "\r\n") {
		return "\r"
	}
	return ""
}

func (c *Config) setCustom(text string) error {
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
	c.custom, c.patch = text, patch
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
