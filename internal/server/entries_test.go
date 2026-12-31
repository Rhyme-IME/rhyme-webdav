package server

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func Test查看词库(t *testing.T) {
	server, _ := start(t)
	for _, name := range []string{"/Rime/", "/Rime/sync/", "/Rime/sync/pc/"} {
		expect(t, 201, "MKCOL", server.URL+name, "")
	}
	text := "# Rime user dictionary\n#@/db_name\twanxiang\n" +
		"nǐ hǎo \t你好\tc=5 d=1 t=3\nnǐ hǎo \t拟好\tc=1 d=0.9 t=3\nlǜ sè \t绿色\tc=9 d=1 t=2\nshān chú \t删除\tc=-1 d=0 t=4\n损坏的行\n"
	var many strings.Builder
	for i := range entriesPerPage + 20 {
		fmt.Fprintf(&many, "cí \t词%d\tc=0 d=0 t=1\n", i)
	}
	expect(t, 201, "PUT", server.URL+"/Rime/sync/pc/wanxiang.userdb.txt", text)
	expect(t, 201, "PUT", server.URL+"/Rime/sync/pc/many.userdb.txt", many.String())

	client := browser(t)
	request := func(directory, name, query, page string) (int, int, string) {
		t.Helper()
		form := url.Values{"directory": {directory}, "device": {"pc"}, "name": {name}, "query": {query}, "page": {page}}
		response, err := client.Get(server.URL + "/.ui/api/entries?" + form.Encode())
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var result struct {
			Total   int
			Entries []entry
		}
		if response.StatusCode == 200 {
			if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
		}
		var words []string
		for _, entry := range result.Entries {
			words = append(words, entry.Text)
		}
		return response.StatusCode, result.Total, strings.Join(words, " ")
	}
	if status, _, _ := request("Rime/sync", "wanxiang", "", ""); status != 401 {
		t.Fatal("未登录时返回", status)
	}
	post(t, client, server.URL+"/.ui/api/login", account(user, password))
	for query, want := range map[string]string{"": "绿色 你好 拟好", "nihao": "你好 拟好", "nǐ h": "你好 拟好", "lvse": "绿色", "好": "你好 拟好", "删除": "", "'": ""} {
		if status, _, got := request("Rime/sync", "wanxiang", query, ""); status != 200 || got != want {
			t.Errorf("搜索 %q 得到 %d %q，应为 %q", query, status, got, want)
		}
	}
	if _, total, got := request("Rime/sync", "many", "", "1"); total != entriesPerPage+20 || len(strings.Fields(got)) != 20 {
		t.Error("第二页", total, got)
	}
	if status, _, got := request("Rime/sync", "many", "", "9223372036854775807"); status != 200 || got != "" {
		t.Error("超出范围的页", status, got)
	}
	if status, _, _ := request("Rime/sync", "none", "", ""); status != 404 {
		t.Error("词库不存在时返回", status)
	}
	for _, directory := range []string{"../..", "Rime/../Rime/sync"} {
		if status, _, _ := request(directory, "wanxiang", "", ""); status != 400 {
			t.Error("危险路径返回", status)
		}
	}
}

func Test查看上下文词库(t *testing.T) {
	text := "A;我们 \t实施\tc=2 d=0 t=0\nA;他们逝世 \t我们\tc=1 d=0 t=0\nA;#NUM \t个\tc=5 d=0 t=0\n" +
		"S;床前明月光 \t疑是地上霜\tc=4 d=0 t=0\nS;疑是地上霜 \t-\tc=3 d=0 t=0\nA;删除 \t记录\tc=-1 d=0 t=0\n"
	for query, want := range map[string]string{
		"":   "（数字）>个 床前明月光>疑是地上霜 疑是地上霜>（到此结束） 我们>实施 他们逝世>我们",
		"我们": "我们>实施 他们逝世>我们",
		"逝世": "他们逝世>我们",
		"数字": "（数字）>个",
		// 内部标记不参与搜索。
		"a": "", "A;": "", "#NUM": "",
	} {
		found, err := readEntries(strings.NewReader(text), query, true)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, entry := range found {
			got = append(got, entry.Code+">"+entry.Text)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("搜索 %q 得到 %q，应为 %q", query, got, want)
		}
	}
	// 其他词库的编码保持原样。
	if found, err := readEntries(strings.NewReader(text), "", false); err != nil || found[0].Code != "A;#NUM" {
		t.Error("其他词库", found, err)
	}
}
