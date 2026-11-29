package zhixun

import (
	"os"
	"strconv"
	"strings"
)

const AccountManagedMessage = "账号由统一认证中心管理"

// PolicyEnabled reports whether this deployment opts into the Zhixun policy.
func PolicyEnabled() bool {
	enabled, _ := strconv.ParseBool(strings.TrimSpace(os.Getenv("ZHIXUN_POLICY_ENABLED")))
	return enabled
}
