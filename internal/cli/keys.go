package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/splittingatom/hadron/internal/models"
)

const keysUsage = `usage: hadron keys ls
       hadron keys set <name or id> --tools=core|planner|coordinator
  ls lists the project's API keys, never their secrets.
  set changes which MCP tools the key sees, at once and with the same secret.
  Changing an owner key needs an owner key in HADRON_API_KEY.
  hadron keys create works on the server; see: hadron keys`

// cmdKeys lists the project's keys and changes the tool set of one.
func cmdKeys(c *Client, base string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(keysUsage)
	}
	data, err := c.Get(base + "/keys")
	if err != nil {
		return err
	}
	var keys []models.APIKey
	if err := json.Unmarshal(data, &keys); err != nil {
		return err
	}
	switch {
	case args[0] == "ls" && len(args) == 1:
		for _, k := range keys {
			fmt.Fprintf(out, "%s  %s, %s tools%s\n", k.Name, k.Role, k.ToolSet, keyNotes(&k, time.Now()))
		}
		return nil
	case args[0] == "set" && len(args) == 3 && strings.HasPrefix(args[2], "--tools="):
		for _, k := range keys {
			if k.Name != args[1] && k.ID.String() != args[1] {
				continue
			}
			data, err := c.Patch(base+"/keys/"+k.ID.String(), map[string]any{"tool_set": strings.TrimPrefix(args[2], "--tools=")})
			if err != nil {
				return err
			}
			if err := json.Unmarshal(data, &k); err != nil {
				return err
			}
			fmt.Fprintf(out, "key %s has the %s tools\n", k.Name, k.ToolSet)
			return nil
		}
		return fmt.Errorf("the project has no key %q; hadron keys ls lists them", args[1])
	}
	return errors.New(keysUsage)
}

func keyNotes(k *models.APIKey, now time.Time) string {
	notes := ""
	if k.Access == models.AccessViewer {
		notes += ", read-only"
	}
	if k.Personal() {
		notes += ", personal key of " + k.OwnerName
	}
	if k.AgentID != nil {
		notes += ", agent " + *k.AgentID
	}
	switch {
	case k.Expired(now):
		notes += ", expired " + k.ExpiresAt.Format("2006-01-02")
	case k.ExpiresAt != nil:
		notes += ", expires " + k.ExpiresAt.Format("2006-01-02")
	}
	return notes
}
