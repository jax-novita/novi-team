package cli

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	b "github.com/jax-novita/nvi/internal/backend"
)

func money(n int64) string {
	sign := ""
	if n < 0 {
		sign = "-"
	}
	digits := strings.TrimPrefix(strconv.FormatInt(n, 10), "-")
	for len(digits) < 5 {
		digits = "0" + digits
	}
	i := len(digits) - 4
	return sign + digits[:i] + "." + digits[i:]
}

var amountPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)

func budgetAmount(value string) (int64, error) {
	invalid := errors.New("expected USD >= 1.00 with at most two decimal places")
	if !amountPattern.MatchString(value) {
		return 0, invalid
	}
	whole, fraction, _ := strings.Cut(value, ".")
	units, err := strconv.ParseInt(whole+(fraction + "0000")[:4], 10, 64)
	if err != nil || units < 10000 {
		return 0, invalid
	}
	return units, nil
}

func member(rows []b.Budget, target string) (b.Budget, error) {
	var matches []b.Budget
	for _, m := range rows {
		if m.Member == target || strings.EqualFold(m.Email, target) {
			matches = append(matches, m)
		}
	}
	if len(matches) == 0 || target == "" {
		return b.Budget{}, errors.New("member not found")
	}
	if len(matches) > 1 {
		return b.Budget{}, errors.New("ambiguous email; use the member ID from nvi member ls")
	}
	return matches[0], nil
}

func (a *app) quota(ctx context.Context) error {
	rows, err := a.api.Budgets(ctx, a.cred.Access)
	if err != nil {
		return err
	}
	me, err := member(rows, a.cred.Identity.Member)
	if err != nil {
		return err
	}
	balance, err := a.api.Balance(ctx, a.cred.Access)
	if err != nil && b.Status(err) != 403 {
		return err
	}
	data := map[string]any{"member": me, "units_per_usd": 10000}
	if err == nil {
		data["team_balance_usd"] = money(balance)
	}
	if a.json {
		return a.show(data)
	}
	a.print("%s %s  used=$%s", me.Type, me.Cycle, money(me.Used))
	if me.Type != "Unlimited" {
		a.print("  limit=$%s  remaining=$%s", money(me.Limit), money(me.Remaining))
	}
	if err == nil {
		a.print("  team balance=$%s", money(balance))
	}
	a.print("\n")
	return nil
}

func (a *app) listMembers(ctx context.Context) error {
	rows, err := a.api.Budgets(ctx, a.cred.Access)
	if err != nil {
		return err
	}
	if a.json {
		return a.show(rows)
	}
	a.print("EMAIL\tMEMBER\tROLE\tSTATUS\tBUDGET\tLIMIT USD\tUSED USD\n")
	for _, r := range rows {
		a.print("%s\t%s\t%s\t%s\t%s %s\t%s\t%s\n", r.Email, r.Member, r.Role, r.Status, r.Type, r.Cycle, money(r.Limit), money(r.Used))
	}
	return nil
}

func isAdmin(role string) bool {
	return strings.EqualFold(role, "owner") || strings.EqualFold(role, "admin")
}

func (a *app) memberCmd() *cobra.Command {
	parent := &cobra.Command{Use: "member", Short: "Manage company members and budgets", PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		if err := a.prepare(cmd, args); err != nil {
			return err
		}
		if cmd.Flags().Changed("models") && a.cred.Method == "oauth" {
			return exit{1, "unsupported: OAuth temporary keys cannot have model policies"}
		}
		if !isAdmin(a.cred.Identity.Role) {
			return exit{1, "403: team owner or admin required"}
		}
		return nil
	}}
	parent.AddCommand(simple("ls", "List active and invited members", a.listMembers), a.setCmd())
	for _, action := range []string{"add", "remove"} {
		parent.AddCommand(&cobra.Command{Use: action + " <email-or-id>", Short: action + " a team member", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			target := args[0]
			var err error
			if action == "add" {
				addr, e := mail.ParseAddress(target)
				if e != nil || addr.Address != target {
					return errors.New("expected a single email address")
				}
				err = a.api.Invite(ctx, a.cred.Access, target)
			} else {
				rows, e := a.api.Budgets(ctx, a.cred.Access)
				if e != nil {
					return e
				}
				m, e := member(rows, target)
				if e != nil {
					return e
				}
				if m.Member == "" || m.Member == a.cred.Identity.Member || strings.EqualFold(m.Role, "owner") {
					return errors.New("cannot remove self, owner or pending invitation")
				}
				err = a.api.Remove(ctx, a.cred.Access, m.Member)
			}
			switch b.Status(err) {
			case 401, 403, 404, 405, 501:
				return exit{1, "not completed: open https://novita.ai/settings/team and use Invite or Remove in the company team"}
			}
			if err == nil {
				a.print("%s request accepted\n", action)
			}
			return err
		}})
	}
	return parent
}

func (a *app) setCmd() *cobra.Command {
	var amount, cycle, models string
	cmd := &cobra.Command{Use: "set <member-or-key-id>", Short: "Change a member budget or regular key policy", Args: cobra.ExactArgs(1)}
	f := cmd.Flags()
	f.StringVar(&amount, "budget-usd", "", "USD, minimum 1.00")
	f.StringVar(&cycle, "cycle", "monthly", "monthly, one-time or unlimited")
	f.StringVar(&models, "models", "", "allowed model IDs for a key string ID")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		target := args[0]
		if f.Changed("models") {
			if f.Changed("cycle") || f.Changed("budget-usd") {
				return errors.New("use a separate command for the budget")
			}
			if strings.HasPrefix(target, "oauth_") {
				return exit{1, "unsupported: OAuth temporary keys cannot have model policies"}
			}
			names := strings.Split(models, ",")
			for i, name := range names {
				names[i] = strings.TrimSpace(name)
				if names[i] == "" {
					return errors.New("empty model ID")
				}
			}
			if err := a.api.SetModels(ctx, a.cred.Access, target, names); err != nil {
				return err
			}
			a.print("Model policy updated.\n")
			return nil
		}
		change := b.Budget{}
		switch cycle {
		case "monthly":
			change.Type = "Recurring"
			change.Cycle = "Monthly"
		case "one-time":
			change.Type = "One-time"
		case "unlimited":
			change.Type = "Unlimited"
			if f.Changed("budget-usd") {
				return errors.New("omit --budget-usd for unlimited")
			}
		default:
			return errors.New("invalid cycle")
		}
		if cycle != "unlimited" {
			units, err := budgetAmount(amount)
			if err != nil {
				return err
			}
			change.Limit = units
		}
		rows, err := a.api.Budgets(ctx, a.cred.Access)
		if err != nil {
			return err
		}
		m, err := member(rows, target)
		if err != nil {
			return err
		}
		if m.Member == "" || !strings.EqualFold(m.Status, "active") {
			return errors.New("member is not active")
		}
		change.Member = m.Member
		if err = a.api.SetBudget(ctx, a.cred.Access, change); err != nil {
			return fmt.Errorf("budget write not confirmed; check member ls: %w", err)
		}
		rows, err = a.api.Budgets(ctx, a.cred.Access)
		got, lookup := member(rows, m.Member)
		if err != nil || lookup != nil || got.Limit != change.Limit || got.Type != change.Type || (change.Type == "Recurring" && got.Cycle != change.Cycle) {
			return exit{1, "budget update unverified; check nvi member ls before retrying"}
		}
		if a.json {
			return a.show(got)
		}
		a.print("Budget verified: %s %s USD %s\n", got.Type, got.Cycle, money(got.Limit))
		return nil
	}
	return cmd
}
