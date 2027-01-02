// Package seeddata 新库里要有的默认值：内置的模型目录、各个 AI 用途的默认预算。
// 各种数据库种的是这同一份；怎么只补缺的、语句怎么写，在各自的方言里
package seeddata

// AIModel 模型目录里的一行（ai_provider_models）；同一家的同一个型号只有一行
type AIModel struct {
	Provider      string
	Model         string
	DisplayName   string
	IsDefault     int // 1 = 这一家默认用的，每家一个
	SortOrder     int
	ContextWindow int // tokens
}

// AIModels 内置的模型目录。每次启动补上缺的行，已有的行（含用户改过的）不动
var AIModels = []AIModel{
	// Gemini 2.5 系列
	{"gemini", "gemini-2.5-flash", "Gemini 2.5 Flash", 1, 1, 1048576},
	{"gemini", "gemini-2.5-flash-lite", "Gemini 2.5 Flash Lite", 0, 2, 1048576},
	{"gemini", "gemini-2.5-pro", "Gemini 2.5 Pro", 0, 3, 1048576},
	// OpenAI
	{"openai", "gpt-4o", "GPT-4o", 1, 1, 128000},
	{"openai", "gpt-4o-mini", "GPT-4o Mini", 0, 2, 128000},
	{"openai", "gpt-4-turbo", "GPT-4 Turbo", 0, 3, 128000},
	{"openai", "gpt-4", "GPT-4", 0, 4, 8192},
	{"openai", "o1", "o1", 0, 5, 200000},
	{"openai", "o1-mini", "o1 Mini", 0, 6, 128000},
	// Anthropic（模型 ID 不带日期后缀）
	{"anthropic", "claude-haiku-5-5", "Claude Haiku 5.5", 1, 1, 1000000},
	{"anthropic", "claude-sonnet-5-6", "Claude Sonnet 5.6", 0, 2, 1000000},
	{"anthropic", "claude-sonnet-5-5", "Claude Sonnet 5.5", 0, 3, 1000000},
	{"anthropic", "claude-opus-5-6", "Claude Opus 5.6", 0, 4, 1000000},
	{"anthropic", "claude-opus-5-5", "Claude Opus 5.5", 0, 5, 1000000},
	{"anthropic", "claude-fable-5-2", "Claude Fable 5.2", 0, 6, 1000000},
	// Ollama (本地部署)
	{"ollama", "qwen2.5:14b", "Qwen 2.5 14B", 1, 1, 32768},
	{"ollama", "qwen2.5:7b", "Qwen 2.5 7B", 0, 2, 32768},
	{"ollama", "qwen2.5:32b", "Qwen 2.5 32B", 0, 3, 32768},
	{"ollama", "llama3.1:8b", "Llama 3.1 8B", 0, 4, 131072},
	{"ollama", "deepseek-r1:14b", "DeepSeek R1 14B", 0, 5, 65536},
	// AWS Bedrock（东京 In-Region on-demand；context_window 取模型卡标称值的保守整数）
	// ⚠️ 冒烟（流式 + 多轮 tool call）不通过的模型须从此处移除
	{"bedrock", "qwen.qwen3-235b-a22b-2507-v1:0", "Qwen3 235B A22B", 1, 1, 256000},
	{"bedrock", "openai.gpt-oss-120b-1:0", "gpt-oss 120B", 0, 2, 128000},
	{"bedrock", "minimax.minimax-m2.5", "MiniMax M2.5", 0, 3, 196000},
}

// RoleBudget 一个 AI 用途的默认预算（ai_role_budget）
type RoleBudget struct {
	Role                    string
	DailyInputTokenLimit    int
	DailyOutputTokenLimit   int
	DailyCallLimit          int
	MonthlyInputTokenLimit  int
	MonthlyOutputTokenLimit int
	MonthlyCallLimit        int
	AutoTriggerMinSeverity  string
}

// RoleBudgets 各个 AI 用途的默认预算。只在一行都没有时写进去
var RoleBudgets = []RoleBudget{
	{"background", 400000, 100000, 50, 4000000, 1000000, 500, "low"},
	{"chat", 800000, 200000, 100, 8000000, 2000000, 1000, "off"},
	{"analysis", 1600000, 400000, 20, 8000000, 2000000, 100, "high"},
}
