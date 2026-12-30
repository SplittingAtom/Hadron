package service

import "testing"

func TestKeyLimitsFromEnv(t *testing.T) {
	for _, c := range []struct {
		personal, project string
		want              [2]int
		ok                bool
	}{{"", "", [2]int{10, 50}, true}, {" 3 ", "7", [2]int{3, 7}, true}, {"0", "", [2]int{10, 50}, false}, {"", "many", [2]int{10, 50}, false}} {
		got, err := KeyLimitsFromEnv(func(name string) string {
			return map[string]string{EnvPersonalKeyLimit: c.personal, EnvProjectKeyLimit: c.project}[name]
		})
		if (err == nil) != c.ok || got.Personal != c.want[0] || got.Project != c.want[1] {
			t.Errorf("%q, %q: %+v, %v", c.personal, c.project, got, err)
		}
	}
}
