// generated_frames.go 栈上哪些帧落在生成的代码里：看文件头的公认标记。

package codelocate

import (
	"context"
	"sync"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate/frames"
	"AtlHyper/atlhyper_master/code/codelocate/origin"
	"AtlHyper/atlhyper_master/shared/model"
)

// isGenerated 这个文件是不是生成的（文件头的公认标记）；一个文件只读一次，与片段同一份缓存。
// 没读到（限流、太大、次数用完……）时按不是生成的算，并写原因：没判
func (lc *locating) isGenerated(ctx context.Context, repoPath string) bool {
	if !frames.HasGeneratedMarker(repoPath) {
		return false
	}
	if g, done := lc.generated[repoPath]; done {
		return g
	}
	if lc.headReads >= maxGeneratedReads {
		lc.reason(model.CodeLocGeneratedUnchecked)
		return false
	}
	lc.headReads++
	f, err := lc.readHead(ctx, repoPath)
	if err != nil {
		lc.reason(model.CodeLocGeneratedUnchecked)
		return false
	}
	if lc.generated == nil {
		lc.generated = map[string]bool{}
	}
	lc.generated[repoPath] = frames.IsGenerated(repoPath, f.Content)
	return lc.generated[repoPath]
}

// fileHead 读一个文件的结果
type fileHead struct {
	file *codehost.File
	err  error
}

func (lc *locating) readHead(ctx context.Context, repoPath string) (*codehost.File, error) {
	if h := lc.heads[repoPath]; h != nil {
		return h.file, h.err
	}
	return lc.l.d.Code.ReadFile(ctx, lc.sc.repo, repoPath, lc.sha)
}

// prefetchHeads 最靠里的几帧（新旧判断看几帧就几帧）一定要认是不是生成的，它们的文件一起读，不一个等一个
func (lc *locating) prefetchHeads(ctx context.Context) {
	lc.heads = map[string]*fileHead{}
	var wg sync.WaitGroup
	seen := 0
	for _, f := range lc.out.Frames {
		if f.Match != frames.MatchExact {
			continue
		}
		if seen++; seen > origin.StackFrames {
			break
		}
		if lc.heads[f.RepoPath] != nil || !frames.HasGeneratedMarker(f.RepoPath) {
			continue
		}
		h := &fileHead{}
		lc.heads[f.RepoPath] = h
		wg.Go(func() { h.file, h.err = lc.l.d.Code.ReadFile(ctx, lc.sc.repo, f.RepoPath, lc.sha) })
	}
	wg.Wait()
}

// markGenerated 从出错那一帧往外认生成的代码（不算自己的代码），记下自己写的、精确到行的帧；
// 自己写的够新旧判断看的帧数就停，后面的帧进不了主位置也进不了新旧判断，不为它们读文件
func (lc *locating) markGenerated(ctx context.Context) (anyGenerated bool) {
	lc.prefetchHeads(ctx)
	for i := range lc.out.Frames {
		f := &lc.out.Frames[i]
		if f.Match != frames.MatchExact {
			continue
		}
		if len(lc.located) < origin.StackFrames && lc.isGenerated(ctx, f.RepoPath) {
			f.Class, anyGenerated = model.ErrorFrameGenerated, true
			continue
		}
		if f.Line > 0 {
			lc.located = append(lc.located, locatedFrame{frameIndex: f.Index, repoPath: f.RepoPath, line: f.Line})
		}
	}
	return anyGenerated
}
