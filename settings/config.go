package settings

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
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
	rulePrefix  = "wanxiang_algebra:/"
	fuzzyPrefix = rulePrefix + "模糊音_"
	contextPath = "user_predict/max_context_length"
	mixedPath   = "wanxiang_mixedcode/tag"
)

// ClassifierPath 是数字后优先的量词列表，留空时关闭。
const ClassifierPath = "user_predict/custom_classifiers"

// 与 wanxiang.schema.yaml 中的列表一致。
const classifiers = "个只名位口人头匹条群批伙多张把件台部块根颗粒滴片朵面扇顶栋座所辆艘架盏支枝杆双对副套打串束排阵堆叠摞扎杯瓶盒包份碗锅盆桶袋罐盘次场局回趟顿番遍声项宗桩款步招年月天周岁秒分刻代期届任夜季本册篇首句段卷幅节堂门帖字行米寸尺里斤两吨克升元角毛笔百千万亿"

// ErrNotInstalled 表示本机没有万象标准版，不需要同步设置。
var ErrNotInstalled = errors.New("没有安装万象拼音标准版")

// Config 是本机的万象设置。
//
// 写在方案里的设置读写 wanxiang.custom.yaml，只改对应的行，保留用户的注释和其他内容。
// 在状态面板中切换的开关读写 user.yaml，这个文件由 librime 生成，没有注释。
// 遇到无法可靠修改的写法时，不返回该项设置，也就不参与同步。
type Config struct {
	// Document 是万象方案和 wanxiang.custom.yaml。
	*Document
	base *Document

	user        *yaml.Node
	userChanged bool
}

// Load 读取设置。shared 是万象所在的目录，user 是用户目录，两者可以相同。
func Load(shared, user string) (*Config, error) {
	// 用户目录中的同名文件优先，与 librime 一致。
	schema, base := filepath.Join(user, schemaFile), filepath.Join(user, defaultFile)
	for name, path := range map[string]*string{schemaFile: &schema, defaultFile: &base} {
		if _, err := os.Stat(*path); errors.Is(err, fs.ErrNotExist) {
			*path = filepath.Join(shared, name)
		}
	}
	if _, err := os.Stat(schema); errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotInstalled
	}
	config := &Config{}
	var err error
	if config.Document, err = LoadDocument(schema, filepath.Join(user, customFile)); err != nil {
		return nil, err
	}
	if config.base, err = LoadDocument(base, filepath.Join(user, defaultCustomFile)); err != nil {
		return nil, err
	}
	data, err := readFile(filepath.Join(user, userFile))
	if err != nil {
		return nil, err
	}
	if config.user, err = parse(data); err != nil {
		return nil, fmt.Errorf("%s 格式错误：%w", userFile, err)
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

// Keys 返回全部可以同步的设置项，按名称排列。
func Keys() []string { return slices.Sorted(maps.Keys(options)) }

// Apply 修改设置，返回需要写入的文件。修改后重新读取一遍，结果不符时不返回任何文件。
func (c *Config) Apply(changes Values) (map[string][]byte, error) {
	before := c.text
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
	if c.text != before {
		files[customFile] = []byte(c.text)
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

// options 的键是各设备共用的名称，rhyme-ios 的 WanxiangOptions 使用同样的名称和取值。
var options = func() map[string]option {
	result := map[string]option{
		"contextual_suggestions": patchFlag("translator/contextual_suggestions"),
		"completion":             patchFlag("translator/enable_completion"),
		"correction":             patchFlag("translator/enable_correction"),
		"fallback_reorder":       patchFlag("user_predict/enable_fallback_reorder"),
		"mixedcode_completion":   patchFlag("wanxiang_mixedcode/enable_completion"),
		"mixedcode":              {readMixed, writeMixed, isFlag},
		"number_classifiers": {
			read:  readClassifiers,
			write: func(c *Config, value string) error { return c.SetClassifiers(value == "true") },
			valid: isFlag,
		},
		"max_context_length": {
			read: func(c *Config) (string, bool) {
				value, ok := c.Get(contextPath)
				if value == "" {
					value = "8"
				}
				return value, ok
			},
			write: func(c *Config, value string) error { return c.Set(contextPath, value) },
			valid: inRange(1, 30),
		},
		"english_spacing": {
			read: func(c *Config) (string, bool) { return c.Get("wanxiang_english/english_spacing") },
			write: func(c *Config, value string) error {
				return c.Set("wanxiang_english/english_spacing", value)
			},
			valid: oneOf("off", "smart", "before", "after"),
		},
		"english":         {readEnglish, writeEnglish, isFlag},
		"slash_commit":    {readSlash, writeSlash, isFlag},
		"page_size":       {readPageSize, func(c *Config, value string) error { return c.Set("menu/page_size", value) }, inRange(1, 10)},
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
			value, ok := c.Get(path)
			if value == "" {
				value = "false"
			}
			return strings.ToLower(value), ok
		},
		write: func(c *Config, value string) error { return c.Set(path, value) },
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
	list := find(c.Document.base, "switches")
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
	value, ok := c.Get(path)
	return strconv.FormatBool(value == "1"), ok
}

func writeEnglish(c *Config, value string) error {
	path, _ := c.englishPath()
	if value == "true" {
		return c.Set(path, "1")
	}
	return c.Set(path, "0")
}

// 翻译器只处理带有指定标签的输入，换成不存在的标签就不再提供候选。写成其他标签时不参与同步。
func readMixed(c *Config) (string, bool) {
	tag, ok := c.Get(mixedPath)
	return strconv.FormatBool(tag != "disabled"), ok && (tag == "" || tag == "abc" || tag == "disabled")
}

func writeMixed(c *Config, value string) error {
	if value == "true" {
		return c.Set(mixedPath, "abc")
	}
	return c.Set(mixedPath, "disabled")
}

// 万象默认打开，而各端的界面默认关闭。没有写明时不参与同步，否则首次同步会把其他设备的开关打开。
func readClassifiers(c *Config) (string, bool) {
	if !c.IsCustom(ClassifierPath) {
		return "", false
	}
	value, ok := c.Get(ClassifierPath)
	return strconv.FormatBool(value != ""), ok
}

// “/”不能作为编码的开头时，会直接上屏。
func readSlash(c *Config) (string, bool) {
	value, ok := c.Get("speller/initials")
	return strconv.FormatBool(!strings.Contains(value, "/")), ok && value != ""
}

func writeSlash(c *Config, value string) error {
	initials, _ := c.Get("speller/initials")
	initials = strings.ReplaceAll(initials, "/", "")
	if value == "false" {
		initials += "/"
	}
	return c.Set("speller/initials", initials)
}

// 方案没有写明候选数时，librime 使用 default.yaml 中的。
func readPageSize(c *Config) (string, bool) {
	value, ok := c.Get("menu/page_size")
	if !ok || value != "" {
		return value, ok
	}
	value, ok = c.base.Get("menu/page_size")
	return value, ok && value != ""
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
