package zocat

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/suisrc/zoo"
	"github.com/suisrc/zoo/zoc"
	"github.com/suisrc/zoo/zoe/gtw"
)

func (aa *FrontHandler) GetProxy(kk string) http.Handler {
	if aa.RouterMap == nil {
		return nil
	}
	aa._map_lock.RLock()
	defer aa._map_lock.RUnlock()
	return aa.RouterMap[kk]
}

func (aa *FrontHandler) NewProxy(kk, vv string) (http.Handler, error) {
	aa._map_lock.Lock()
	defer aa._map_lock.Unlock()
	if vv == "" {
		vv = aa.Config.Routers[kk]
		if vv == "" {
			return nil, fmt.Errorf("router not found: %s", kk)
		}
	}
	var proxy http.Handler
	var err error
	if strings.HasPrefix(vv, "domain+") {
		proxy, err = gtw.NewCustomProxy(vv[7:], "", nil)
	} else if strings.HasPrefix(vv, "domain-") {
		proxy, err = gtw.NewCustomProxy(vv[7:], "", gtw.TransportSkip)
	} else {
		proxy, err = gtw.NewTargetProxy(vv) // 创建目标URL
	}
	if err != nil {
		return nil, err
	}
	if aa.RouterMap == nil {
		aa.RouterMap = make(map[string]http.Handler)
	}
	aa.RouterMap[kk] = proxy
	return proxy, nil
}

// Serve
func (aa *FrontHandler) Serve(zrc *zoo.Ctx) {
	aa.ServeHTTP(zrc.Writer, zrc.Request)
}

// ServeHTTP
// 这里为什么选择 List 作为路由遍历， 而不是 TrieTree ？
// 1. 优先选择 List 遍历的场景
// 路由数量少（如 ≤20 个）：List 遍历的性能更高，实现更简单。
// 路由规则简单：无动态参数、通配符或前缀匹配需求。
// 对性能要求极高：如高频请求的边缘服务或嵌入式系统。
// 2. 优先选择 TrieTree 的场景
// 路由数量多（如 ≥50 个）：TrieTree 的时间复杂度为 O(k)，性能优势明显。
// 路由规则复杂：需要支持动态参数、通配符或前缀匹配。
// 路由频繁更新：TrieTree 的插入和删除操作效率更高（O(k) vs O(n)）
func (aa *FrontHandler) ServeHTTP(rw http.ResponseWriter, rr *http.Request) {
	// 代理路由服务
	for _, kk := range aa.RouterKey {
		if len(kk) > 0 && kk[0] == '@' {
			// action 模式
			if aa.ServeAction(rw, rr, kk) {
				return // 终止服务
			}
		} else if zoo.HasPrepath(rr.URL.Path, kk) {
			// router 模式
			if zoc.IsDebug() {
				zoc.Logf(aa.LogKey+": %s [%s] -> %s\n", kk, rr.URL.Path, aa.Config.Routers[kk])
			}
			if proxy := aa.GetProxy(kk); proxy != nil {
				proxy.ServeHTTP(rw, rr) // 代理访问
			} else if proxy, err := aa.NewProxy(kk, ""); err != nil {
				http.Error(rw, "502 Bad Gateway: "+err.Error(), http.StatusBadGateway)
			} else {
				proxy.ServeHTTP(rw, rr) // 代理访问
			}
			return // 终止服务
		}
	}
	// 一个特殊接口， 解决 cdn 场景下， base url 动态识别问题， 默认返回 /， 优先基于 Referer 识别
	// 由于该接口执行在 Router 之后，所以可以通过 Router 配置，来屏蔽该接口
	if strings.HasSuffix(rr.URL.Path, "/_getbasepath") {
		if referer := rr.Referer(); referer == "" {
			// zoc.Logn(aa.LogKey+": (", rr.URL.Path, ") referer is empty,")
		} else if refurl, err := url.Parse(referer); err != nil {
			zoc.Logn(aa.LogKey+": (", rr.URL.Path, ") parse referer error,", err.Error())
		} else {
			rr.URL.Path = refurl.Path // 替换请求路径， 使用工具函数处理
		}
		basepath := FixReqUrlPath(rr, aa.IndexsKey, "")
		if basepath == "" {
			basepath = "/" // 默认根路径
		}
		if accept := rr.Header.Get("Accept"); accept != "" && strings.HasPrefix(accept, "application/json") {
			// HasPrefix or Contains
			data := `{"success":true,"data":"` + basepath + `"}`
			zoo.WriteResp(rw, "application/json; charset=utf-8", http.StatusOK, []byte(data))
		} else {
			zoo.WriteResp(rw, "text/plain; charset=utf-8", http.StatusOK, []byte(basepath))
		}
		// http.ServeContent(rw, rr, "", time.Now(), bytes.NewReader([]byte(basepath)))
		return // 终止服务
	}
	// --------------------------------------------------------------
	// 前端资源文件识别
	rp := FixReqUrlPath(rr, aa.IndexsKey, "")
	if zoc.IsDebug() {
		zoc.Logf(aa.LogKey+": { path: '%s', raw: '%s', root: '%s'}\n", rr.URL.Path, rr.URL.RawPath, rp)
	}
	// 代理文件系统访问
	if aa.ServeFS != nil {
		rr.Header.Set("X-Req-RootPath", rp) // 标记请求根路径
		aa.ServeFS.ServeHTTP(rw, rr)
		return
	}
	// 当前文件系统访问
	if aa.HttpFS == nil {
		http.Error(rw, "404 Not Found", http.StatusNotFound)
		return
	}
	if aa.Config.Change {
		aa.IndexWithCHG(rw, rr, rp)
	} else {
		aa.IndexWithTRY(rw, rr, rp)
	}
}

// 获取 rootpath 路径
func (aa *FrontHandler) GetRootPath(rr *http.Request) (string, string) {
	apath := ""
	rpath := FixReqUrlPath(rr, aa.IndexsKey, "")
	if ext := filepath.Ext(rr.URL.Path); ext != "" {
		apath = rr.URL.Path // 文件资源
	} else {
		if rpath != "" {
			// 寻找指定索引文件
			apath, _ = aa.Config.Indexs[rpath]
		} else {
			// 通过匹配查询索引文件
			for _, kk := range aa.IndexsKey {
				if rr.URL.Path == kk || zoc.HasPrefixFold(rr.URL.Path, kk+"/") {
					apath = aa.Config.Indexs[kk] // 匹配到, 使用 v 代替 index
					break
				}
			}
		}
	}
	if apath == "" {
		apath = aa.Config.Index
	}
	if !strings.HasPrefix(apath, "/") {
		apath = "/" + apath
	}
	return apath, rpath
}
