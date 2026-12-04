package consts

const (
	AI_GLOBAL_CONFIG_KEY = "AI_GLOBAL_CONFIG"

	// OnlineLoginTokenKey 是前端登录后写入 profile KV 的 key，
	// 它的值就是当前登录账号可用的线上 aibalance API Key。
	// 内置 free-user 额度用尽时用它替换掉默认免费 Key。
	// 关键词: token-online, 前端写入的线上 Key, free-user 替换来源
	OnlineLoginTokenKey = "token-online"
)
