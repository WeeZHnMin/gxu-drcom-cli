// Package accounts 定义账号结构（与 config 包分离以避免循环依赖）。
package accounts

// Account 是一个认证账号。
type Account struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	ISPSuffix string `json:"isp_suffix,omitempty"` // "@cmcc" / "@unicom" / "@telecom" / ""
	// FailCount 持久化的连续失败计数（可选，由 SaveAccounts 写入）。
	FailCount int `json:"fail_count,omitempty"`
	// Disabled 为 true 时账号轮换会跳过该账号。
	Disabled bool `json:"disabled,omitempty"`
}
