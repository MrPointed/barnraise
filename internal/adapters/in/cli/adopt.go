package cli

import (
	"fmt"
	"net/url"

	"github.com/spf13/cobra"
)

// adoptCmd takes over another cluster's item on the same repository.
func (e *env) adoptCmd() *cobra.Command {
	var force, fresh bool
	var title, body, priority string
	c := &cobra.Command{Use: "adopt <item>", Short: "Take over another cluster's stalled item: continue it here, and that cluster stops and closes its own",
		Long: "Another Barnraise working on this repository (a partner's cluster) holds an item that stopped: its machine stopped renewing it, or its branch has not moved for half a day.\n" +
			"adopt creates an item here that continues it on its branch (or from main with --fresh) and records the handover in the repository,\n" +
			"so the other cluster stops its agents on it and closes its own item as done by the new one. An item that still moves needs --force.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := e.ctx()
			defer cancel()
			var it struct {
				ID     string `json:"id"`
				Title  string `json:"title"`
				Branch string `json:"branch"`
			}
			in := map[string]any{"force": force, "fresh": fresh, "title": title, "body": body, "priority": priority}
			path := "/v1/other-work/" + url.PathEscape(args[0]) + "/adopt?" + url.Values{"project": {e.proj(ctx)}}.Encode()
			if err := e.postJSON(ctx, path, in, &it); err != nil {
				return err
			}
			from := "from main"
			if it.Branch != "" {
				from = "on branch " + it.Branch
			}
			fmt.Fprintf(e.out, "%s adopted as %s %s, %s.\nThe other cluster stops it and closes its own item within a few minutes.\n", args[0], it.ID, it.Title, from)
			return nil
		}}
	c.Flags().BoolVar(&force, "force", false, "adopt an item that is still moving (agree with its owner first)")
	c.Flags().BoolVar(&fresh, "fresh", false, "start from main instead of the item's branch")
	c.Flags().StringVar(&title, "title", "", "title of the new item (default: Continue <item>)")
	c.Flags().StringVar(&body, "body", "", "description of the new item (default: why it was adopted and its plan)")
	c.Flags().StringVar(&priority, "priority", "", "P0 to P3 (default P1)")
	return c
}
