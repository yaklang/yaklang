package consts

const (
	AI_GLOBAL_CONFIG_KEY = "AI_GLOBAL_CONFIG"

	// OnlineLoginTokenKey 是前端登录后写入 profile KV 的 key，值是在线账号的登录
	// token（Authorization 凭证），需要向在线服务 (api/apikey) 换取 aibalance
	// API Key，它本身不是 Key。
	// 内置 free-user 额度用尽时用它换取线上 Key 并替换掉默认免费 Key。
	// 关键词: token-online, 登录 token, 在线换 Key, free-user 替换来源
	OnlineLoginTokenKey = "token-online"
)
