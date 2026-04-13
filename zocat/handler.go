package zocat

// 请求会扩展 Header 信息
// X-Req-RootPath: 识别/匹配 的根目录信息
// X-Req-RouteKey: 路由中的非定向指定，而是路由 Key 信息
// Routers: 路由特殊规则说明， 以 @ 开头会激活路由的处理模式
//    @@ 全匹配模式, 要求 key=URL.Path, 返回值Content-Type: text/plain; charset=utf-8
//    @: 请求头标记, 会在请求头 X-Req-RouteKey 增加标记， 便于后面路由处理
//    @> 路由重定向, @>~ 开头, 修改路由的 URL.Path，为指定的路由, 否则使用 303 重定向路由地址
//    @^ 请求重定向, @^~ 开头，使用 request 模式(只支持GET请求)，否认使用 router 模式(支持所有请求)
//    @* 自定义格式, 值格式为 xxx[#code(,content-type)] 完全之定义返回的内容，可使用 {{rid}} 参数
//    @[?] 其他格式, 忽略，跳过

import (
	"flag"
	"io/fs"
	"maps"
	"net/http"
	"slices"
	"sync"

	"github.com/suisrc/zoo"
	"github.com/suisrc/zoo/zoc"
)

var (
	G = struct {
		Config Config `json:"front2"`
	}{}
)

type Config struct {
	ShowPath string            `json:"f2show"`  // 显示 www 文件夹资源
	IsNative bool              `json:"native"`  // 使用原生文件服务
	Index    string            `json:"index"`   // 默认首页文件名, index.html
	Indexs   map[string]string `json:"indexs"`  // index map, 多索引系统，不能已 / 结尾
	Routers  map[string]string `json:"routers"` // 路由表
	TmplRoot string            `json:"tproot"`  // 根目录, /ROOT_PATH, 构建时可以在运行时替换，用于静态资源路径替换
	TmplFile []string          `json:"tpfile"`  // 替换文件, ^app. ^umi. ^runtime. .html .htm .css .map .js // ^ 开头是前缀匹配, 否则是后缀匹配
	Change   bool              `json:"change"`  // 支持文件变动
}

// 初始化方法， 处理 hdl 的而外配置接口
type InitFunc func(hdl *FrontHandler, svc zoo.SvcKit)

func Load(www fs.FS, ifn InitFunc) {

	flag.StringVar(&G.Config.ShowPath, "f2show", "", "show www resource uri")
	flag.BoolVar(&G.Config.IsNative, "f2native", false, "use native file server")
	flag.StringVar(&G.Config.Index, "f2index", "index.html", "index file name")
	flag.Var(zoc.NewStrMap(&G.Config.Indexs, zoo.HM{"/zoo": "index.htm"}), "f2indexs", "index file map")
	flag.Var(zoc.NewStrMap(&G.Config.Routers, zoo.HM{}), "f2routers", "router path replace")
	flag.StringVar(&G.Config.TmplRoot, "f2troot", "/ROOT_PATH", "root path, empty is disabled")
	flag.Var(zoc.NewStrArr(&G.Config.TmplFile, []string{"^app.", "^umi.", "^runtime.", ".html", ".htm", ".css", ".map", ".js", ".json"}), "f2tfile", "replace tmpl file")
	flag.BoolVar(&G.Config.Change, "f2change", false, "change file when file change")

	zoo.Register("41-front2", &G, func(svc zoo.SvcKit) zoo.Closed {
		hdl := NewHandler(www, G.Config, "[_front2_]")
		svc.Router("", hdl.Serve)
		if G.Config.ShowPath != "" {
			svc.Router("GET "+G.Config.ShowPath, hdl.ShowFiles)
		}
		if ifn != nil {
			ifn(hdl, svc) // 初始化方法
		}
		return nil
	})
}

func NewHandler(www fs.FS, cfg Config, log string) *FrontHandler {
	return (&FrontHandler{LogKey: log, Config: cfg}).Init(www)
}

func (hdl *FrontHandler) Init(www fs.FS) *FrontHandler {
	if www != nil {
		hdl.FileFS, _ = GetRefFileMap(www)
		hdl.HttpFS = http.FS(www)
		if hdl.Config.IsNative {
			hdl.ServeFS = http.FileServer(hdl.HttpFS)
		}
	}
	if hdl.Actions == nil {
		hdl.Actions = map[string]ActionFunc{}
		maps.Copy(hdl.Actions, ActionOpts)
	}
	// 按字符串长度倒序
	hdl.RouterKey = []string{}
	for kk := range hdl.Config.Routers {
		if len(kk) > 2 && kk[0] == '@' {
			if _, ok := hdl.Actions[kk[:2]]; !ok {
				zoc.Logn("[_front2_]: routers action not found (ignore),", kk)
				continue // 没有对应的操作， 忽略
			}
		}
		hdl.RouterKey = append(hdl.RouterKey, kk)
	}
	if len(hdl.RouterKey) > 1 {
		slices.SortFunc(hdl.RouterKey, func(l string, r string) int { return len(r) - len(l) })
	}
	// 首页索引
	hdl.IndexsKey = []string{}
	for kk := range hdl.Config.Indexs {
		hdl.IndexsKey = append(hdl.IndexsKey, kk)
	}
	if len(hdl.IndexsKey) > 1 {
		slices.SortFunc(hdl.IndexsKey, func(l string, r string) int { return len(r) - len(l) })
	}
	// 输出日志
	if hdl.LogKey != "" {
		zoc.Logn(hdl.LogKey+": routers", hdl.RouterKey)
		zoc.Logn(hdl.LogKey+": indexes", hdl.IndexsKey)
	}
	return hdl
}

type FrontHandler struct {
	LogKey    string
	Config    Config
	IndexsKey []string
	HttpFS    http.FileSystem // 文件系统, http.FS(wwwFS)
	FileFS    map[string]fs.FileInfo
	RouterMap map[string]http.Handler
	RouterKey []string
	_map_lock sync.RWMutex
	ServeFS   http.Handler // 直接服务, 优先级高，用于自定义配置
	Actions   map[string]ActionFunc
}
