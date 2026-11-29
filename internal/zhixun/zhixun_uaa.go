package zhixun

import (
	"os"
	"strconv"
	"strings"
)

// UAAEnabled requires both switches so disabling the policy restores upstream auth.
func UAAEnabled() bool {
	enabled, _ := strconv.ParseBool(UAAEnv("ENABLED"))
	return PolicyEnabled() && enabled
}

func UAAEnv(key string) string {
	return strings.TrimSpace(os.Getenv("ZHIXUN_UAA_" + key))
}

func UAALoginText() string {
	if value := UAAEnv("LOGIN_TEXT"); value != "" {
		return value
	}
	return "统一认证登录"
}
