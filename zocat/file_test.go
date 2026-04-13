package zocat_test

import (
	"os"
	"strings"
	"testing"
	"zocat/zocat"

	"github.com/suisrc/zoo/zoc"
)

// go test -v zocat/front2/file_test.go -run Test_files

func Test_files(t *testing.T) {
	fim, _ := zocat.GetRefFileMap(os.DirFS("../../www"))
	for k, v := range fim {
		zoc.Logf("%-50s | %-20s | %v", k, v.Name(), v.IsDir())
	}
	zoc.Logn("===============================")
}

// go test -v app/front2/file_test.go -run Test_result

func Test_result(t *testing.T) {
	result := "success"

	res := `{"success": false, "data":0,"showType": 9}`
	if idx := strings.Index(res, `"success":`); idx > 0 && idx+11 < len(res) {
		idx += 10
		if res[idx] == 'f' {
			if strings.Contains(res, `"showType":9`) || strings.Contains(res, `"errshow":9`) {
				result = "redirect"
			} else {
				result = "abnormal"
			}
		} else if res[idx] == ' ' && res[idx+1] == 'f' {
			if strings.Contains(res, `"showType": 9`) || strings.Contains(res, `"errshow": 9`) {
				result = "redirect"
			} else {
				result = "abnormal"
			}
		}
	}
	zoc.Logn("===============================", result)
}
