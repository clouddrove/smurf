package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// githubPackages calls the GitHub Packages API.
type githubPackages struct {
	api, token string
	client     *http.Client
}

// ghcrRemover deletes through the GitHub Packages API, where a digest is the
// name of a package version.
func ghcrRemover(api, token, repository string) remover {
	g := githubPackages{api: api, token: token, client: &http.Client{Timeout: 30 * time.Second}}
	owner, name, _ := strings.Cut(repository, "/")
	return func(ctx context.Context, digests []string) (map[string]string, error) {
		base, ids, err := g.versions(ctx, url.PathEscape(owner), url.PathEscape(name))
		if err != nil {
			return nil, fmt.Errorf("cannot list the package versions, the token needs read:packages and delete:packages: %w", err)
		}
		var errs []error
		refused := map[string]string{}
		for _, d := range digests {
			id, ok := ids[d]
			if !ok {
				continue
			}
			status, err := g.call(ctx, http.MethodDelete, base+"/"+strconv.FormatInt(id, 10), nil)
			switch {
			case err == nil || status == http.StatusNotFound:
			case status == http.StatusBadRequest && strings.Contains(err.Error(), "downloads cannot be deleted"):
				refused[d] = "too many downloads, GitHub does not delete it"
			default:
				errs = append(errs, fmt.Errorf("%s: %w", d, err))
			}
		}
		return refused, errors.Join(errs...)
	}
}

// versions returns the version ID of every digest, and the path of the versions,
// which differs between organizations and people.
func (g githubPackages) versions(ctx context.Context, owner, name string) (base string, ids map[string]int64, err error) {
	const perPage = 100
	path := "/" + owner + "/packages/container/" + name + "/versions"
	base = "/orgs" + path
	ids = map[string]int64{}
	for page := 1; ; page++ {
		var list []struct {
			ID   int64
			Name string
		}
		query := fmt.Sprintf("?per_page=%d&page=%d", perPage, page)
		status, err := g.call(ctx, http.MethodGet, base+query, &list)
		if status == http.StatusNotFound && page == 1 {
			base = "/users" + path
			_, err = g.call(ctx, http.MethodGet, base+query, &list)
		}
		if err != nil {
			return "", nil, err
		}
		for _, v := range list {
			ids[v.Name] = v.ID
		}
		if len(list) < perPage {
			return base, ids, nil
		}
	}
}

// call sends a request and decodes the answer into the given value, if any.
func (g githubPackages) call(ctx context.Context, method, path string, into any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, g.api+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+g.token)
	resp, err := g.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestSize))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode >= 300 {
		var answer struct{ Message string }
		_ = json.Unmarshal(body, &answer)
		return resp.StatusCode, fmt.Errorf("GitHub answered %s: %s", resp.Status, answer.Message)
	}
	if into == nil {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, json.Unmarshal(body, into)
}
