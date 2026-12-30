package cli

import (
	"encoding/csv"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/spf13/cobra"

	b "github.com/jax-novita/novi-team/internal/backend"
)

type usageRow struct {
	Group  string `json:"group"`
	Input  int64  `json:"input_tokens"`
	Output int64  `json:"output_tokens"`
	Cost   string `json:"cost_usd"`
	units  int64
}

const notice = "Personal usage, UTC. Billing may lag by 10-15 minutes."

func (a *app) usageCmd() *cobra.Command {
	var by string
	var asCSV bool
	cmd := &cobra.Command{Use: "usage [today|7d|30d]", Short: "Aggregate your own posted LLM charges", Args: cobra.MaximumNArgs(1)}
	cmd.Flags().StringVar(&by, "by", "model", "model or key")
	cmd.Flags().BoolVar(&asCSV, "csv", false, "CSV output")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if by != "model" && by != "key" || asCSV && a.json {
			return errors.New("choose --by model|key and one output format")
		}
		days := 1
		if len(args) > 0 {
			days = map[string]int{"today": 1, "7d": 7, "30d": 30}[args[0]]
		}
		if days == 0 {
			return errors.New("expected today, 7d or 30d")
		}
		now := time.Now().UTC()
		start := now.Truncate(24*time.Hour).AddDate(0, 0, 1-days)
		bills, err := a.api.Bills(cmd.Context(), a.cred.Access, start, now)
		if b.Status(err) == 403 && !isAdmin(a.cred.Identity.Role) {
			return exit{1, "403: 当前团队权限不允许普通成员查询明细账单，请使用 novi-team quota 查看个人已用金额与剩余预算，或由团队管理员运行 novi-team usage 查看。"}
		}
		if err != nil {
			return err
		}
		groups := map[string]*usageRow{}
		for _, bill := range bills {
			if bill.Member == "" && (a.cred.Identity.KeyID == "" || bill.Key != a.cred.Identity.KeyID) {
				return exit{1, "cannot verify personal attribution of team bills"}
			}
			if bill.Member != "" && bill.Member != a.cred.Identity.Member {
				continue
			}
			name := bill.Model
			if by == "key" {
				name = bill.Key
			}
			row := groups[name]
			if row == nil {
				row = &usageRow{Group: name}
				groups[name] = row
			}
			row.Input += bill.Input
			row.Output += bill.Output
			row.units += bill.Cost
			row.Cost = money(row.units)
		}
		rows := make([]*usageRow, 0, len(groups))
		for _, row := range groups {
			rows = append(rows, row)
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].Group < rows[j].Group })
		if a.json {
			return a.show(map[string]any{"notice": notice, "by": by, "rows": rows})
		}
		if asCSV {
			fmt.Fprintln(a.stderr, notice)
			w := csv.NewWriter(a.out)
			_ = w.Write([]string{by, "input_tokens", "output_tokens", "cost_usd"})
			for _, r := range rows {
				_ = w.Write([]string{a.clean(r.Group), fmt.Sprint(r.Input), fmt.Sprint(r.Output), r.Cost})
			}
			w.Flush()
			return w.Error()
		}
		a.print("%s\n%s\tINPUT\tOUTPUT\tUSD\n", notice, by)
		for _, r := range rows {
			a.print("%s\t%d\t%d\t%s\n", r.Group, r.Input, r.Output, r.Cost)
		}
		return nil
	}
	return cmd
}
