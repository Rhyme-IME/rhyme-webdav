// Package mirror 在本地 Rime 同步目录和 WebDAV 之间搬运词库快照，规则与 rhyme-ios 的 Packages/RimeSync 一致。
package mirror

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrUnauthorized = errors.New("WebDAV 用户名或密码错误，或该账号没有访问权限")
	ErrNotFound     = errors.New("WebDAV 上不存在该路径")
)

// Item 是目录中的一项。
type Item struct {
	Name  string
	IsDir bool
	// Version 是内容版本。优先使用 ETag，服务器不提供时退回到修改时间加大小。
	Version string
}

// Client 是同步所需的最小 WebDAV 客户端，不提供删除操作。
type Client struct {
	root               *url.URL
	username, password string
	http               *http.Client
}

// NewClient 检查地址并创建客户端。
func NewClient(server, username, password string) (*Client, error) {
	root, err := url.Parse(strings.TrimSpace(server))
	if err != nil || root.Host == "" || (root.Scheme != "http" && root.Scheme != "https") {
		return nil, errors.New("服务器地址无效，需要以 http:// 或 https:// 开头")
	}
	return &Client{root: root, username: username, password: password, http: &http.Client{
		Timeout: 5 * time.Minute,
		// 重定向会丢掉 PROPFIND 方法和请求体，直接报告状态码更容易排查。
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

type multistatus struct {
	XMLName   xml.Name `xml:"DAV: multistatus"`
	Responses []struct {
		Href  string `xml:"DAV: href"`
		Props []struct {
			Collection *struct{} `xml:"DAV: prop>resourcetype>collection"`
			ETag       string    `xml:"DAV: prop>getetag"`
			Modified   string    `xml:"DAV: prop>getlastmodified"`
			Length     string    `xml:"DAV: prop>getcontentlength"`
		} `xml:"DAV: propstat"`
	} `xml:"DAV: response"`
}

// List 列出目录内容，不包含目录自身。
func (c *Client) List(ctx context.Context, path []string) ([]Item, error) {
	const body = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/><d:getetag/><d:getlastmodified/><d:getcontentlength/></d:prop></d:propfind>`
	target := c.url(path, true)
	data, err := c.do(ctx, "PROPFIND", target, []byte(body), http.StatusMultiStatus)
	if err != nil {
		return nil, err
	}
	return parse(data, target)
}

func parse(data []byte, base *url.URL) ([]Item, error) {
	var result multistatus
	if err := xml.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("服务器返回的内容不是有效的 WebDAV 响应：%w", err)
	}
	own := segments(base)
	var items []Item
	for _, response := range result.Responses {
		// href 可能是完整地址，也可能只是路径。
		target, err := base.Parse(strings.TrimSpace(response.Href))
		if err != nil {
			continue
		}
		parts := segments(target)
		if len(parts) != len(own)+1 {
			continue
		}
		item := Item{Name: parts[len(parts)-1]}
		var etag, modified, length string
		for _, prop := range response.Props {
			item.IsDir = item.IsDir || prop.Collection != nil
			etag, modified, length = etag+prop.ETag, modified+prop.Modified, length+prop.Length
		}
		// Apache 对刚写入的文件先返回弱 ETag，约 1 秒后变成强 ETag，按同一版本处理。
		if item.Version = strings.TrimPrefix(etag, "W/"); item.Version == "" {
			item.Version = modified + "|" + length
		}
		items = append(items, item)
	}
	return items, nil
}

func segments(u *url.URL) []string {
	trimmed := strings.Trim(u.Path, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

func (c *Client) Download(ctx context.Context, path []string) ([]byte, error) {
	return c.do(ctx, http.MethodGet, c.url(path, false), nil, http.StatusOK)
}

func (c *Client) Upload(ctx context.Context, path []string, data []byte) error {
	_, err := c.do(ctx, http.MethodPut, c.url(path, false), data, http.StatusOK, http.StatusCreated, http.StatusNoContent)
	return err
}

// MakeDirectory 创建目录。目录已存在时服务器返回 405，视为成功。
func (c *Client) MakeDirectory(ctx context.Context, path []string) error {
	_, err := c.do(ctx, "MKCOL", c.url(path, true), nil, http.StatusCreated, http.StatusMethodNotAllowed)
	return err
}

// url 拼接地址。目录以斜杠结尾，否则部分服务器会重定向。
func (c *Client) url(path []string, directory bool) *url.URL {
	parts := make([]string, 0, len(path)+1)
	for _, name := range path {
		parts = append(parts, url.PathEscape(name))
	}
	if directory {
		parts = append(parts, "/")
	}
	return c.root.JoinPath(parts...)
}

func (c *Client) do(ctx context.Context, method string, target *url.URL, body []byte, accepted ...int) ([]byte, error) {
	header := http.Header{}
	if method == "PROPFIND" {
		header.Set("Depth", "1")
		header.Set("Content-Type", "application/xml; charset=utf-8")
	}
	data, _, err := c.exchange(ctx, method, target, body, header, accepted...)
	return data, err
}

// exchange 发送请求，返回响应的内容和头部。状态码不符时也返回头部。
func (c *Client) exchange(ctx context.Context, method string, target *url.URL, body []byte, header http.Header, accepted ...int) ([]byte, http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	request.Header = header
	request.SetBasicAuth(c.username, c.password)
	response, err := c.http.Do(request)
	if err != nil {
		return nil, nil, fmt.Errorf("无法连接服务器：%w", err)
	}
	defer response.Body.Close()
	for _, status := range accepted {
		if response.StatusCode == status {
			data, err := io.ReadAll(response.Body)
			return data, response.Header, err
		}
	}
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, response.Header, ErrUnauthorized
	case http.StatusNotFound:
		return nil, response.Header, fmt.Errorf("%w：%s", ErrNotFound, target.Path)
	case http.StatusNotModified:
		return nil, response.Header, errNotModified
	case http.StatusConflict:
		return nil, response.Header, fmt.Errorf("%w：%s", errConflict, target.Path)
	default:
		return nil, response.Header, fmt.Errorf("WebDAV 返回错误 %d：%s", response.StatusCode, target.Path)
	}
}
