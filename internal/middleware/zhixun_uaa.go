package middleware

import "github.com/Tencent/WeKnora/internal/zhixun"

func skipsZhixunAuthBodyLogging(path string) bool {
	return zhixun.UAAEnabled() && path == "/api/v1/auth/login"
}
