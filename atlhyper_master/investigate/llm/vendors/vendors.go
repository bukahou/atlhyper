// Package vendors 程序认得哪几家模型厂商：引用了哪家的包，哪家就登记上（llm.Register）。
// 按厂商名字取说明、建客户端的包都引用本包；加一家，在这里加一行
package vendors

import (
	_ "AtlHyper/atlhyper_master/investigate/llm/anthropic"
	_ "AtlHyper/atlhyper_master/investigate/llm/bedrock"
	_ "AtlHyper/atlhyper_master/investigate/llm/gemini"
	_ "AtlHyper/atlhyper_master/investigate/llm/ollama"
	_ "AtlHyper/atlhyper_master/investigate/llm/openai"
	_ "AtlHyper/atlhyper_master/investigate/llm/openaicompat"
)
