// Package dialogue 提供对话模型输出的文本分段工具。
package dialogue

import (
	"context"
	"strings"
)

// SentenceDelimiters 定义流式文本触发句段发送的标点集合。
var SentenceDelimiters = map[rune]struct{}{
	',': {}, '，': {}, '。': {}, '！': {}, '？': {}, '；': {},
	'.': {}, '!': {}, '?': {}, ';': {}, '\n': {},
}

// Segment 将 LLM token 流按标点切分为可直接交给 TTS 的完整句段。
// 输入通道关闭后，仍会发送剩余的非空文本；上下文取消时立即停止。
func Segment(ctx context.Context, tokens <-chan string) <-chan string {
	output := make(chan string, 8)
	go func() {
		defer close(output)
		var pending strings.Builder
		flush := func() bool {
			text := strings.TrimSpace(pending.String())
			pending.Reset()
			if text == "" {
				return true
			}
			select {
			case output <- text:
				return true
			case <-ctx.Done():
				return false
			}
		}
		for {
			select {
			case <-ctx.Done():
				return
			case token, ok := <-tokens:
				if !ok {
					flush()
					return
				}
				for _, r := range token {
					pending.WriteRune(r)
					if _, found := SentenceDelimiters[r]; found && !flush() {
						return
					}
				}
			}
		}
	}()
	return output
}
