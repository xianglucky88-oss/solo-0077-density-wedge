package webkit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
)

type Check func(Probe) error

type Probe struct{ handler http.Handler }

func runCheck(handler http.Handler, checks map[string]Check, name string) error {
	names := make([]string, 0, len(checks))
	for key := range checks {
		names = append(names, key)
	}
	slices.Sort(names)
	if name == "all" {
		for _, key := range names {
			if err := runCheck(handler, checks, key); err != nil {
				return err
			}
		}
		return nil
	}
	check, ok := checks[name]
	if !ok {
		return fmt.Errorf("未知检查 %q，可用：%v", name, names)
	}
	if err := check(Probe{handler}); err != nil {
		return fmt.Errorf("%s：%w", name, err)
	}
	fmt.Println("通过", name)
	return nil
}

func (p Probe) Call(method, path string, value, target any, status int) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	result := httptest.NewRecorder()
	p.handler.ServeHTTP(result, request)
	if result.Code != status {
		return fmt.Errorf("%s %s：状态 %d，预期 %d，响应 %s", method, path, result.Code, status, result.Body.String())
	}
	if target != nil {
		return json.Unmarshal(result.Body.Bytes(), target)
	}
	return nil
}

// CallBytes 发起生产 HTTP 入口请求并返回原始状态码与响应体，
// 供检查验证非 JSON 产物（如自包含 HTML 调色件）。
func (p Probe) CallBytes(method, path string, value any) (int, []byte, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return 0, nil, err
	}
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	result := httptest.NewRecorder()
	p.handler.ServeHTTP(result, request)
	return result.Code, result.Body.Bytes(), nil
}
