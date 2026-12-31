package server

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	entriesPerPage = 100
	// predictName 是万象拼音的上下文词库，编码列存的是上文，不是拼音。
	predictName = "predict"
)

// entry 是词库中的一个词。
type entry struct {
	Text  string `json:"text"`
	Code  string `json:"code"`
	Count int    `json:"count"`
}

// entries 按次数从多到少返回一页词条。
func (u *ui) entries(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !u.signedIn(r) {
		http.Error(w, "需要登录", http.StatusUnauthorized)
		return
	}
	form := r.URL.Query()
	name, ok := cleanPath(form.Get("directory") + "/" + form.Get("device") + "/" + form.Get("name") + snapshotSuffix)
	page, err := strconv.Atoi(cmp.Or(form.Get("page"), "0"))
	if !ok || err != nil || page < 0 {
		http.Error(w, "请求无效", http.StatusBadRequest)
		return
	}
	file, err := u.server.root.Open(path.Join(filesDir, name))
	if errors.Is(err, fs.ErrNotExist) {
		http.Error(w, "词库不存在", http.StatusNotFound)
		return
	}
	var found []entry
	if err == nil {
		defer file.Close()
		found, err = readEntries(file, form.Get("query"), form.Get("name") == predictName)
	}
	if err != nil {
		slog.Error("读取词库失败", "path", name, "error", err)
		http.Error(w, "读取词库失败", http.StatusInternalServerError)
		return
	}
	total := len(found)
	start := min(page, total/entriesPerPage+1) * entriesPerPage
	found = found[min(start, total):min(start+entriesPerPage, total)]
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{"total": total, "pageSize": entriesPerPage, "entries": append([]entry{}, found...)})
}

// readEntries 读取 librime 导出的词库，每行是“编码<Tab>词<Tab>c=次数 d=权重 t=时间”。
// predict 表示这是万象拼音的上下文词库，编码换成可读的上文。
func readEntries(input io.Reader, query string, predict bool) ([]entry, error) {
	query = strings.TrimSpace(query)
	code := foldCode(query)
	var found []entry
	lines := bufio.NewScanner(input)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		if strings.HasPrefix(lines.Text(), "#") {
			continue
		}
		fields := strings.Split(lines.Text(), "\t")
		if len(fields) < 3 {
			continue
		}
		count, ok := commits(fields[2])
		// 次数为负数表示用户已经删除这个词，保留记录是为了让其他设备也删除。
		if !ok || count < 0 {
			continue
		}
		item := entry{Text: fields[1], Code: strings.TrimSpace(fields[0]), Count: count}
		if predict {
			item = readablePredict(item)
		}
		if strings.Contains(item.Text, query) || code != "" && strings.Contains(foldCode(item.Code), code) {
			found = append(found, item)
		}
	}
	slices.SortStableFunc(found, func(a, b entry) int { return cmp.Compare(b.Count, a.Count) })
	return found, lines.Err()
}

// readablePredict 去掉上下文词库的内部标记，格式取自万象拼音的 lua/wanxiang/user_predict.lua。
// “A;”是自动学习的记录，“S;”是手工联想。
func readablePredict(item entry) entry {
	if before, ok := strings.CutPrefix(item.Code, "A;"); ok {
		item.Code = before
		if before == "#NUM" {
			item.Code = "（数字）"
		}
	} else if before, ok := strings.CutPrefix(item.Code, "S;"); ok {
		item.Code = before
		if item.Text == "-" {
			item.Text = "（到此结束）"
		}
	}
	return item
}

func commits(value string) (int, bool) {
	for field := range strings.FieldsSeq(value) {
		if text, ok := strings.CutPrefix(field, "c="); ok {
			count, err := strconv.Atoi(text)
			return count, err == nil
		}
	}
	return 0, false
}

var toneless = strings.NewReplacer(
	"ā", "a", "á", "a", "ǎ", "a", "à", "a", "ē", "e", "é", "e", "ě", "e", "è", "e",
	"ī", "i", "í", "i", "ǐ", "i", "ì", "i", "ō", "o", "ó", "o", "ǒ", "o", "ò", "o",
	"ū", "u", "ú", "u", "ǔ", "u", "ù", "u", "ǖ", "v", "ǘ", "v", "ǚ", "v", "ǜ", "v", "ü", "v",
	"ń", "n", "ň", "n", "ǹ", "n", "ḿ", "m", " ", "", "'", "",
)

// foldCode 去掉声调和分隔，搜索时可以直接输入 nihao。
func foldCode(text string) string { return toneless.Replace(strings.ToLower(text)) }
