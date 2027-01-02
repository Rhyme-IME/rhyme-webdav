package settings

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testSchema = `
switches:
  - name: emoji
    states: [表情关, 表情开]
  - options: [user_predict_off, user_predict_reorder, user_predict_post]
  - name: english
    reset: 1
translator:
  enable_completion: true
  contextual_suggestions: false
wanxiang_english:
  english_spacing: smart
wanxiang_mixedcode:
  enable_completion: true
user_predict:
  enable_fallback_reorder: false
speller:
  initials: zyxZYX/
  algebra:
    __patch:
      - wanxiang_algebra:/base/全拼
`

func load(t *testing.T, custom, user string) *Config {
	t.Helper()
	directory := t.TempDir()
	for name, text := range map[string]string{schemaFile: testSchema, customFile: custom, userFile: user, defaultFile: "menu:\n  page_size: 6\n"} {
		if text == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(directory, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	config, err := Load(directory, directory)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func apply(t *testing.T, config *Config, changes Values) map[string]string {
	t.Helper()
	files, err := config.Apply(changes)
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]string{}
	for name, data := range files {
		result[name] = string(data)
	}
	return result
}

func Test读取默认设置(t *testing.T) {
	got := load(t, "", "").Values()
	want := Values{
		"contextual_suggestions": "false", "completion": "true", "correction": "false", "fallback_reorder": "false",
		"mixedcode": "true", "mixedcode_completion": "true", "max_context_length": "8", "english_spacing": "smart", "english": "true", "slash_commit": "false", "page_size": "6",
		"emoji": "false", "english_chinese": "false", "charset_filter": "false", "tone_display": "false",
		"script": "s2s", "user_predict": "off",
	}
	for key := range options {
		if strings.HasPrefix(key, "fuzzy/") {
			want[key] = "false"
		}
	}
	if !maps.Equal(got, want) {
		t.Fatalf("得到 %v\n应为 %v", got, want)
	}
}

func Test只改动对应的行(t *testing.T) {
	custom := "# 说明\r\npatch:\r\n  # 图标\r\n  schema/icon: RimeWinIcon/zh.ico\r\n" +
		"  translator/contextual_suggestions: true  # 语言模型\r\n  speller/algebra:\r\n    __patch:\r\n" +
		"      #- wanxiang_algebra:/模糊音_nl\r\n      - wanxiang_algebra:/模糊音_z_zh\r\n      - wanxiang_algebra:/base/全拼  \r\n"
	config := load(t, custom, "")
	files := apply(t, config, Values{"contextual_suggestions": "false", "fuzzy/nl": "true", "fuzzy/z_zh": "false", "english": "false"})
	want := strings.NewReplacer(
		"patch:\r\n  # 图标", "patch:\r\n  switches/@2/reset: 0\r\n  # 图标",
		"contextual_suggestions: true", "contextual_suggestions: false",
		"#- wanxiang_algebra:/模糊音_nl", "- wanxiang_algebra:/模糊音_nl",
		"- wanxiang_algebra:/模糊音_z_zh", "#- wanxiang_algebra:/模糊音_z_zh",
	).Replace(custom)
	if files[customFile] != want || len(files) != 1 {
		t.Fatalf("得到：\n%s\n应为：\n%s", files[customFile], want)
	}
}

func Test没有自定义文件时新建(t *testing.T) {
	for _, custom := range []string{"", "patch:", "# 只有注释", "patch:\n", "customization: 1\n"} {
		files := apply(t, load(t, custom, ""), Values{"fuzzy/s_sh": "true", "slash_commit": "true", "page_size": "5"})
		got := load(t, files[customFile], "")
		values := got.Values()
		if values["fuzzy/s_sh"] != "true" || values["slash_commit"] != "true" || values["page_size"] != "5" {
			t.Fatalf("从 %q 得到：\n%s", custom, files[customFile])
		}
		// 模糊音要排在基础规则之前。
		if strings.Index(files[customFile], "模糊音") > strings.Index(files[customFile], "base/全拼") {
			t.Fatal(files[customFile])
		}
	}
}

func Test无法识别的写法不参与同步(t *testing.T) {
	values := load(t, "patch:\n  translator/+:\n    enable_completion: false\n  speller/algebra/+:\n    - derive/a/b\n  switches/@last/reset: 0\n", "").Values()
	for _, key := range []string{"completion", "contextual_suggestions", "fuzzy/nl", "english"} {
		if value, ok := values[key]; ok {
			t.Errorf("不应返回 %s，得到 %s", key, value)
		}
	}
	if values["mixedcode_completion"] != "true" {
		t.Error("其他设置应不受影响")
	}
	if _, err := load(t, "", "").Apply(Values{"page_size": "99"}); err == nil {
		t.Error("应拒绝无效的取值")
	}
}

func Test混合编码和上文长度(t *testing.T) {
	custom := "patch:\n  user_predict/max_context_length: 12  # 上文\n  wanxiang_mixedcode/enable_completion: false\n"
	config := load(t, custom, "")
	if values := config.Values(); values["max_context_length"] != "12" || values["mixedcode"] != "true" {
		t.Fatal(values)
	}
	files := apply(t, config, Values{"max_context_length": "6", "mixedcode": "false"})
	want := "patch:\n  wanxiang_mixedcode/tag: disabled\n  user_predict/max_context_length: 6  # 上文\n  wanxiang_mixedcode/enable_completion: false\n"
	if files[customFile] != want {
		t.Fatalf("得到：\n%s\n应为：\n%s", files[customFile], want)
	}
	files = apply(t, load(t, want, ""), Values{"mixedcode": "true"})
	if !strings.Contains(files[customFile], "wanxiang_mixedcode/tag: abc\n") {
		t.Fatal(files[customFile])
	}
	if _, ok := load(t, "patch:\n  wanxiang_mixedcode/tag: mixed\n", "").Values()["mixedcode"]; ok {
		t.Error("自定义的标签不应参与同步")
	}
	for _, value := range []string{"0", "31", "08", "true"} {
		if Accepts("max_context_length", value) {
			t.Errorf("应拒绝 %s", value)
		}
	}
}

func Test状态面板的开关(t *testing.T) {
	config := load(t, "", "var:\n  last_build_time: 1798785531\n  option:\n    user_predict_off: false\n    user_predict_reorder: true\n    full_pinyin: true\n")
	if got := config.Values()["user_predict"]; got != "reorder" {
		t.Fatal(got)
	}
	files := apply(t, config, Values{"user_predict": "post", "script": "s2tw", "emoji": "true", "tone_display": "true"})
	if len(files) != 1 || !strings.Contains(files[userFile], "last_build_time: 1798785531") || !strings.Contains(files[userFile], "full_pinyin: false") {
		t.Fatal(files)
	}
	values := load(t, "", files[userFile]).Values()
	if values["user_predict"] != "post" || values["script"] != "s2tw" || values["emoji"] != "true" || values["tone_display"] != "true" {
		t.Fatal(values)
	}
}

func Test往返后恢复原样(t *testing.T) {
	data, err := os.ReadFile("testdata/windows.custom.yaml")
	if err != nil {
		t.Fatal(err)
	}
	config := load(t, string(data), "")
	before := config.Values()
	if before["fuzzy/en_eng"] != "true" || before["fuzzy/nl"] != "false" || before["slash_commit"] != "true" {
		t.Fatal(before)
	}
	flipped := Values{}
	for key, value := range before {
		if value == "true" {
			flipped[key] = "false"
		} else if value == "false" {
			flipped[key] = "true"
		}
	}
	apply(t, config, flipped)
	apply(t, config, before)
	if !maps.Equal(config.Values(), before) || !strings.Contains(config.text, "schema/icon: RimeWinIcon/zh.ico") {
		t.Fatal(config.text)
	}
}

func Test万象与用户文件分开存放(t *testing.T) {
	shared, user := t.TempDir(), t.TempDir()
	write := func(directory, name, text string) {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Load(shared, user); err != ErrNotInstalled {
		t.Fatal(err)
	}
	write(shared, schemaFile, testSchema)
	write(shared, defaultFile, "menu:\n  page_size: 6\n")
	config, err := Load(shared, user)
	if err != nil || config.Values()["page_size"] != "6" {
		t.Fatal(config, err)
	}
	// 用户目录中的同名文件优先。
	write(user, defaultFile, "menu:\n  page_size: 5\n")
	write(user, defaultCustomFile, "")
	if config, err = Load(shared, user); err != nil || config.Values()["page_size"] != "5" {
		t.Fatal(config, err)
	}
	write(user, defaultCustomFile, "patch:\n  menu/page_size: 9\n")
	if config, err = Load(shared, user); err != nil || config.Values()["page_size"] != "9" {
		t.Fatal(config, err)
	}
}

func Test更换双拼方案(t *testing.T) {
	names := []string{"全拼", "自然码", "小鹤双拼"}
	config := load(t, "", "")
	if name, ok := config.Rule("base/", names); !ok || name != "全拼" {
		t.Fatal(name, ok)
	}
	if err := config.SetRule("base/", names, "全拼"); err != nil || config.Text() != "" {
		t.Fatal("没有变化时不应修改", config.Text(), err)
	}
	if err := config.SetRule("base/", names, "小鹤双拼"); err != nil {
		t.Fatal(err)
	}
	if want := "patch:\n  speller/algebra:\n    __patch:\n      - wanxiang_algebra:/base/小鹤双拼\n"; config.Text() != want {
		t.Fatalf("得到：\n%s", config.Text())
	}
	// 注释、其他规则和模糊音都不受影响。
	config = load(t, "patch:\n  speller/algebra:\n    __patch:\n      - wanxiang_algebra:/模糊音_nl\n      - wanxiang_algebra:/base/自然码  # 说明\n      - wanxiang_algebra:/26jian\n", "")
	if err := config.SetRule("base/", names, "全拼"); err != nil {
		t.Fatal(err)
	}
	if want := "patch:\n  speller/algebra:\n    __patch:\n      - wanxiang_algebra:/模糊音_nl\n      - wanxiang_algebra:/base/全拼  # 说明\n      - wanxiang_algebra:/26jian\n"; config.Text() != want {
		t.Fatalf("得到：\n%s", config.Text())
	}
	// 没有收录的方案保持原样。
	config = load(t, "patch:\n  speller/algebra:\n    __patch:\n      - wanxiang_algebra:/base/乱序17\n", "")
	if name, ok := config.Rule("base/", names); ok || config.SetRule("base/", names, "全拼") == nil {
		t.Fatal(name)
	}
}

func Test量词优先写明后才参与同步(t *testing.T) {
	const key = "number_classifiers"
	if value, ok := load(t, "", "").Values()[key]; ok {
		t.Errorf("没有写明时不应参与，得到 %q", value)
	}
	for _, custom := range []string{"patch:\n  user_predict/custom_classifiers:\n    - 个只\n", "patch:\n  user_predict/custom_classifiers/+:\n    - 枚\n"} {
		if value, ok := load(t, custom, "").Values()[key]; ok {
			t.Errorf("手写的列表不应参与，得到 %q", value)
		}
	}
	config := load(t, "patch:\n  user_predict/custom_classifiers: \"\"\n", "")
	if config.Values()[key] != "false" {
		t.Fatal(config.Values())
	}
	files := apply(t, config, Values{key: "true"})
	if !strings.Contains(files[customFile], "个只名位口") || load(t, files[customFile], "").Values()[key] != "true" {
		t.Fatal(files)
	}
}
