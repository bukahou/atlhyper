package githubhost

import (
	"context"
	"fmt"

	"github.com/shurcooL/githubv4"

	"AtlHyper/atlhyper_master/code/codehost"
)

// blameQuery 按行追溯（REST 没有，只有 GraphQL 的 Commit.blame）；字段与变量都是结构化的，⛔ 不拼查询字符串
type blameQuery struct {
	Repository struct {
		Object struct {
			Commit struct {
				Blame struct {
					Ranges []struct {
						StartingLine int
						EndingLine   int
						Commit       struct {
							Oid           githubv4.GitObjectID
							Message       string
							URL           githubv4.URI
							CommittedDate githubv4.DateTime
							Author        struct {
								Name string
								Date githubv4.GitTimestamp
							}
						}
					}
				} `graphql:"blame(path: $path)"`
			} `graphql:"... on Commit"`
		} `graphql:"object(oid: $oid)"`
	} `graphql:"repository(owner: $owner, name: $name)"`
}

func (h *Host) Blame(ctx context.Context, repo, sha, path string) ([]codehost.BlameRange, error) {
	owner, name, err := split(repo)
	if err != nil {
		return nil, err
	}
	if !codehost.FullSHA(sha) {
		return nil, fmt.Errorf("%w: 按行追溯要完整提交号", codehost.ErrInvalid)
	}
	clean, err := codehost.CleanPath(path, false)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var q blameQuery
	vars := map[string]any{
		"owner": githubv4.String(owner), "name": githubv4.String(name),
		"oid": githubv4.GitObjectID(sha), "path": githubv4.String(clean),
	}
	if err := h.gql.Query(ctx, &q, vars); err != nil {
		return nil, h.mapErr("blame", codehost.ResourceGraphQL, err)
	}
	ranges := q.Repository.Object.Commit.Blame.Ranges
	if len(ranges) == 0 {
		return nil, fmt.Errorf("%w: 这个提交下没有 %s 的追溯", codehost.ErrNotFound, clean)
	}
	out := make([]codehost.BlameRange, 0, len(ranges))
	for _, r := range ranges {
		at := r.Commit.Author.Date.Time
		if at.IsZero() {
			at = r.Commit.CommittedDate.Time
		}
		link := ""
		if r.Commit.URL.URL != nil {
			link = r.Commit.URL.String()
		}
		out = append(out, codehost.BlameRange{StartLine: r.StartingLine, EndLine: r.EndingLine, Commit: codehost.Commit{
			SHA: string(r.Commit.Oid), Message: r.Commit.Message, Author: r.Commit.Author.Name, Date: at, URL: link}})
	}
	return out, nil
}
