package cli

import (
	"fmt"
	"net/url"
)

// cmdBlock records that the first ticket must be finished before the second
// can start.
func cmdBlock(c *Client, base string, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: hadron block <blocker-ticket-id> <blocked-ticket-id>")
	}
	if _, err := c.Post(base+"/tickets/"+args[0]+"/dependencies", map[string][]string{"blocks": {args[1]}}); err != nil {
		return err
	}
	fmt.Printf("%s now blocks %s\n", args[0], args[1])
	return nil
}

// cmdUnblock removes that dependency.
func cmdUnblock(c *Client, base string, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: hadron unblock <blocker-ticket-id> <blocked-ticket-id>")
	}
	if err := c.Delete(base + "/tickets/" + args[0] + "/dependencies?blocks=" + url.QueryEscape(args[1])); err != nil {
		return err
	}
	fmt.Printf("%s no longer blocks %s\n", args[0], args[1])
	return nil
}
