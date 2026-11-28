package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

type verifyResult struct {
	Commit  string `json:"commit"`
	Passed  bool   `json:"passed"`
	Pending bool   `json:"pending"`
	Text    string `json:"text"`
}

// verifyCmd runs, through the daemon, the checks the item's delivery would
// run, on the work committed now. A pass counts for the delivery, so the
// check runs once instead of once in the session and again on delivery.
func (e *env) verifyCmd() *cobra.Command {
	var item string
	c := &cobra.Command{Use: "verify", Short: "Run the checks your delivery would run, on your work now; a pass counts for the delivery", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			v, err := e.verify(cmd.Context(), def(item, os.Getenv("BARNRAISE_ITEM")))
			if err != nil {
				return err
			}
			if e.json {
				e.printAny(v)
				return nil
			}
			fmt.Fprintln(e.out, strings.TrimSpace(v.Text))
			if !v.Passed && !v.Pending {
				return exitCode(1)
			}
			return nil
		}}
	c.Flags().StringVar(&item, "item", "", "item id (default: BARNRAISE_ITEM)")
	return c
}

// verify waits for the checks however long they take: the usual client
// gives up after two minutes, and a check runs for 5 to 40.
func (e *env) verify(ctx context.Context, item string) (verifyResult, error) {
	cl := e.client()
	hc := *cl.HTTP
	hc.Timeout = 0
	q := url.Values{"project": {e.proj(ctx)}, "item": {item}}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, cl.BaseURL+"/v1/items/verify?"+q.Encode(), nil)
	if err != nil {
		return verifyResult{}, err
	}
	r.Header.Set("Authorization", "Bearer "+cl.Token)
	resp, err := hc.Do(r)
	if err != nil {
		return verifyResult{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		var m map[string]string
		if json.Unmarshal(body, &m) == nil && m["error"] != "" {
			return verifyResult{}, fmt.Errorf("%s", m["error"])
		}
		return verifyResult{}, fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var v verifyResult
	return v, json.Unmarshal(body, &v)
}
