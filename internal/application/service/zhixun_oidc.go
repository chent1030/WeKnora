package service

import (
	"errors"

	"github.com/Tencent/WeKnora/internal/zhixun"
)

func zhixunOIDCProvisioningError() error {
	if zhixun.PolicyEnabled() {
		return errors.New(zhixun.AccountManagedMessage)
	}
	return nil
}
