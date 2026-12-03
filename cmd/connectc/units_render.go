package main

import (
	"fmt"
	"slices"
	"strings"
)

type unitSpec struct {
	description, workDir, user, runtimeDir, restart string
	exec, groups, caps, writable                    []string
	root, wantsBroker, devices                      bool
}

func renderUnit(spec unitSpec) []byte {
	var b strings.Builder
	line := func(key, value string) { fmt.Fprintf(&b, "%s=%s\n", key, value) }
	b.WriteString(unitsHeader)
	b.WriteString("[Unit]\n")
	line("Description", spec.description)
	if spec.wantsBroker {
		// Wants, not Requires: a provider keeps running while the broker restarts.
		line("Wants", brokerUnit+".service")
		line("After", brokerUnit+".service")
	}
	b.WriteString("\n[Service]\n")
	if spec.root {
		b.WriteString("# force_root = true: " + rootScope(spec.caps) + ".\n")
		line("User", "root")
	} else {
		line("User", spec.user)
	}
	line("Group", unitGroup)
	if len(spec.groups) != 0 {
		line("SupplementaryGroups", strings.Join(spec.groups, " "))
	}
	if spec.devices {
		b.WriteString("# install.sh adds the groups of this daemon's devices in " + devicesDropIn + ".\n")
	}
	args := make([]string, len(spec.exec))
	for i, arg := range spec.exec {
		args[i] = execArg(arg)
	}
	line("ExecStart", strings.Join(args, " "))
	line("WorkingDirectory", spec.workDir)
	if spec.runtimeDir != "" {
		line("RuntimeDirectory", spec.runtimeDir)
		line("RuntimeDirectoryMode", "0750")
	}
	line("UMask", "0007")
	line("Restart", spec.restart)
	line("RestartSec", "1s")
	switch {
	case len(spec.caps) != 0:
		caps := strings.Join(spec.caps, " ")
		if !spec.root {
			line("AmbientCapabilities", caps)
		}
		line("CapabilityBoundingSet", caps)
	case !spec.root:
		line("CapabilityBoundingSet", "")
	}
	// Hardening that leaves device access, /sys, realtime scheduling, the
	// clock, and socket families alone, since robot services may need them.
	line("NoNewPrivileges", "yes")
	line("ProtectSystem", "strict")
	line("ProtectHome", "yes")
	line("PrivateTmp", "yes")
	line("ProtectControlGroups", "yes")
	line("ProtectHostname", "yes")
	if !slices.Contains(spec.caps, "CAP_SYS_MODULE") {
		line("ProtectKernelModules", "yes")
	}
	if !slices.Contains(spec.caps, "CAP_SYSLOG") {
		line("ProtectKernelLogs", "yes")
	}
	line("RestrictNamespaces", "yes")
	line("RestrictSUIDSGID", "yes")
	line("LockPersonality", "yes")
	line("SystemCallArchitectures", "native")
	if len(spec.writable) != 0 {
		line("ReadWritePaths", strings.Join(spec.writable, " "))
	}
	b.WriteString("\n[Install]\nWantedBy=multi-user.target\n")
	return []byte(b.String())
}

// execArg quotes one ExecStart word and escapes systemd specifiers and
// environment expansion.
func execArg(arg string) string {
	arg = strings.NewReplacer("%", "%%", "$", "$$").Replace(arg)
	if arg != "" && !strings.ContainsAny(arg, " \t\"'\\;") {
		return arg
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(arg) + `"`
}
