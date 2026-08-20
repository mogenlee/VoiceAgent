package dialogue

import (
	"context"
	"testing"
)

// TestSegment 验证中英文标点和流结束剩余文本都会正确分段。
func TestSegment(t *testing.T) {
	tokens := make(chan string, 2)
	tokens <- "你好，请问"
	tokens <- "有什么？谢谢"
	close(tokens)
	var got []string
	for text := range Segment(context.Background(), tokens) {
		got = append(got, text)
	}
	want := []string{"你好，", "请问有什么？", "谢谢"}
	if len(got) != len(want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	}
}
