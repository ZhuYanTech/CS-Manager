package privatepath

import "testing"

func TestPrivateGroup(t *testing.T) {
	const nss = "passwd: files systemd\ngroup: files systemd\n"
	const users = "root:x:0:0::/root:/bin/bash\nlocal:x:1000:1001::/home/local:/bin/bash\n"
	const groups = "root:x:0:\nlocal:x:1001:\n"
	for _, test := range []struct {
		name, source, users, groups string
		want                        bool
	}{
		{"private", nss, users, groups, true},
		{"explicit", nss, users, "local:x:1001:local", true},
		{"shared primary", nss, users + "other:x:1002:1001::/home/other:/bin/bash", groups, false},
		{"shared secondary", nss, users, "local:x:1001:local,other", false},
		{"missing group", nss, users, "", false},
		{"duplicate group", nss, users, groups + "other:x:1001:", false},
		{"domain", nss + "initgroups: files sss\n", users, groups, false},
		{"missing source", "", users, groups, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := privateGroup("1000", "1001", test.source, test.users, test.groups); got != test.want {
				t.Fatalf("got %t, want %t", got, test.want)
			}
		})
	}
}
