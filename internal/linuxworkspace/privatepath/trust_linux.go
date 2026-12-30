// Package privatepath checks Linux installation permissions without invoking
// a shell, an external identity utility or a network account lookup.
package privatepath

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Trusted permits writes only by the current account or root. Ubuntu's
// umask 0002 also gives the user's private primary group write permission.
// Accept that case only when local account records prove it is not shared
// and no extended POSIX ACL could grant an additional writer.
func Trusted(path string, info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || info.Mode()&(0002|os.ModeSetuid|os.ModeSetgid|os.ModeSymlink) != 0 {
		return false
	}
	uid := uint32(os.Getuid())
	if st.Uid != 0 && st.Uid != uid {
		return false
	}
	if info.Mode().Perm()&0020 == 0 {
		return true
	}
	if uid == 0 || st.Uid != uid || st.Gid != uint32(os.Getgid()) || os.Getegid() != os.Getgid() {
		return false
	}
	if _, err := unix.Lgetxattr(path, "system.posix_acl_access", nil); !errors.Is(err, unix.ENODATA) {
		return false
	}
	nss, e1 := os.ReadFile("/etc/nsswitch.conf")
	users, e2 := os.ReadFile("/etc/passwd")
	groups, e3 := os.ReadFile("/etc/group")
	return e1 == nil && e2 == nil && e3 == nil && privateGroup(
		strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getgid()), string(nss), string(users), string(groups))
}

func privateGroup(uid, gid, nss, users, groups string) bool {
	// Local passwd/group files alone cannot rule out LDAP or domain users.
	var localUsers, localGroups bool
	for line := range strings.SplitSeq(nss, "\n") {
		line, _, _ = strings.Cut(line, "#")
		key, services, _ := strings.Cut(line, ":")
		key = strings.TrimSpace(key)
		if key != "passwd" && key != "group" && key != "initgroups" {
			continue
		}
		services = strings.Join(strings.Fields(services), " ")
		if services != "files" && services != "files systemd" {
			return false
		}
		localUsers = localUsers || key == "passwd"
		localGroups = localGroups || key == "group"
	}
	if !localUsers || !localGroups {
		return false
	}
	name := ""
	for line := range strings.SplitSeq(users, "\n") {
		fields := strings.SplitN(line, ":", 5)
		if len(fields) < 4 || (fields[2] != uid && fields[3] != gid) {
			continue
		}
		if name != "" || fields[2] != uid || fields[3] != gid || fields[0] == "" {
			return false
		}
		name = fields[0]
	}
	found := false
	for line := range strings.SplitSeq(groups, "\n") {
		fields := strings.SplitN(line, ":", 4)
		if len(fields) != 4 || fields[2] != gid {
			continue
		}
		if found || fields[0] != name || (fields[3] != "" && fields[3] != name) {
			return false
		}
		found = true
	}
	return name != "" && found
}
