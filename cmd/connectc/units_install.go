package main

import (
	"fmt"
	"github.com/amar-jay/amarconnect/internal/projectconfig"
	"slices"
	"sort"
	"strings"
)

func renderInstall(system projectconfig.Systemd, units []daemonUnit, unitNames []string, needsFull bool) []byte {
	var daemons, users, groups []string
	users = append(users, serviceUser(brokerUnit))
	for _, unit := range units {
		daemons = append(daemons, unit.name)
		if !unit.settings.ForceRoot && !slices.Contains(users, unit.settings.User) {
			users = append(users, unit.settings.User)
		}
		for _, group := range unit.settings.Groups {
			if group != unitGroup && !slices.Contains(groups, group) {
				groups = append(groups, group)
			}
		}
	}
	sort.Strings(groups)
	var rootNotice strings.Builder
	for _, unit := range units {
		if unit.settings.ForceRoot {
			fmt.Fprintf(&rootNotice, "echo %s >&2\n", shellQuote("notice: "+rootWarning(unit.name, unit.settings.Capabilities)))
		}
	}
	var deviceGrants strings.Builder
	for _, unit := range units {
		if unit.settings.ForceRoot {
			continue
		}
		deviceGrants.WriteString("grant_devices " + unit.name)
		devices := make([]string, 0, len(unit.settings.Devices))
		for device := range unit.settings.Devices {
			devices = append(devices, device)
		}
		sort.Strings(devices)
		for _, device := range devices {
			deviceGrants.WriteString(" " + shellQuote(device) + " " + unit.settings.Devices[device])
		}
		deviceGrants.WriteString("\n")
	}
	services := make([]string, len(unitNames))
	for i, name := range unitNames {
		services[i] = name + ".service"
	}
	list := func(values []string) string { return strings.Join(values, " ") }
	fullCheck := ""
	if needsFull {
		fullCheck = `if [ -x "$bin_dir/connectd" ] && ! "$bin_dir/connectd" --help 2>/dev/null | grep -q connectd-full; then
	echo "$bin_dir/connectd is the lite broker, but project.toml uses QUIC or Tailcat;" \
		"bundle connectd-full with CONNECTD_BIN=/path/to/connectd-full" >&2
	exit 1
fi
`
	}

	var b strings.Builder
	b.WriteString(unitsHeader)
	fmt.Fprintf(&b, `# Installs the project's daemons and units. Run it as root from any directory,
# usually through `+"`make install`"+`. The optional argument is the build directory.
set -eu
cd "$(dirname "$0")/../.."
bin_dir=${1:-bin}
prefix=%[1]s

# grant_devices UNIT [DEVICE ACCESS]... gives UNIT what it needs to open each
# device with ACCESS (r, w, or rw) on this host. A device that everyone can
# access needs nothing. Otherwise a group other than root must have the access;
# the unit gets that group through a drop-in, so the generated unit is the same
# everywhere. The drop-in records each device's group ("-" for none). A device
# unplugged during a later install keeps its record, so reinstalling never
# revokes access that the configuration still asks for.
grant_devices() {
	unit=$1
	shift
	dropin=/etc/systemd/system/$unit.service.d
	conf=$dropin/50-amarconnect-devices.conf
	granted=
	records=
	while [ $# -gt 0 ]; do
		device=$1
		access=$2
		shift 2
		case $access in
		r) need=4 what=read ;;
		w) need=2 what=write ;;
		*) need=6 what="read and write" ;;
		esac
		if [ -e "$device" ]; then
			group=$(stat -L -c %%G "$device")
			mode=0$(stat -L -c %%a "$device")
			if [ $((mode & need)) -eq "$need" ]; then
				group=-
			elif [ "$group" = root ] || [ $(((mode >> 3) & need)) -ne "$need" ]; then
				echo "$unit: $device does not allow $what access to everyone or to a group other than root;" \
					"add a udev rule in deploy/udev that assigns it a group" >&2
				exit 1
			fi
		else
			group=$(awk -v device="$device" '$1 == "#" && $2 == "device" && $3 == device { print $5 }' "$conf" 2>/dev/null)
			if [ -z "$group" ]; then
				echo "warning: $unit: $device is not present and has no record from an earlier install;" \
					"connect it and run install.sh again" >&2
				continue
			fi
			echo "$unit: $device is not present; keeping its recorded access" >&2
		fi
		records="$records# device $device group $group
"
		case " $granted - " in
		*" $group "*) ;;
		*) granted="$granted $group" ;;
		esac
	done
	if [ -n "$granted" ]; then
		install -d -m 0755 "$dropin"
		printf '# Written by install.sh from devices in project.toml.\n%%s[Service]\nSupplementaryGroups=%%s\n' \
			"$records" "${granted# }" >"$conf"
		echo "$unit: granted device group(s):$granted"
	elif [ -n "$records" ]; then
		install -d -m 0755 "$dropin"
		printf '# Written by install.sh from devices in project.toml.\n%%s' "$records" >"$conf"
	else
		rm -f "$conf"
	fi
}

if [ "$(id -u)" -ne 0 ]; then
	echo "install.sh must run as root (make install runs it with sudo)" >&2
	exit 1
fi
%[10]sfor daemon in %[2]s; do
	if [ ! -x "$bin_dir/$daemon" ]; then
		echo "missing $bin_dir/$daemon; run make build first" >&2
		exit 1
	fi
done
%[12]s# Check everything before changing the system. A missing group is created only
# when one of the project's udev rules assigns it to a device.
for group in %[3]s; do
	if ! getent group "$group" >/dev/null &&
		! grep -qs "GROUP:\{0,1\}=\"$group\"" deploy/udev/*.rules; then
		echo "group $group does not exist; create it or add a udev rule in deploy/udev that assigns it" >&2
		exit 1
	fi
done
for rule in deploy/polkit/*.rules; do
	if [ -e "$rule" ] && [ ! -d /etc/polkit-1/rules.d ]; then
		echo "$rule needs polkit with JavaScript rules (/etc/polkit-1/rules.d)" >&2
		exit 1
	fi
done

getent group %[4]s >/dev/null || groupadd --system %[4]s
# udev ignores a rule whose group does not exist, so create those groups first.
for group in $(sed -n 's/.*GROUP:\{0,1\}="\([^"]*\)".*/\1/p' deploy/udev/*.rules 2>/dev/null | sort -u); do
	getent group "$group" >/dev/null || groupadd --system "$group"
done
nologin=$(command -v nologin || echo /bin/false)
for user in %[5]s; do
	id -u "$user" >/dev/null 2>&1 ||
		useradd --system --gid %[4]s --no-create-home --home-dir /nonexistent --shell "$nologin" "$user"
done

udev_rules=no
for rule in deploy/udev/*.rules; do
	[ -e "$rule" ] || continue
	install -m 0644 "$rule" "/etc/udev/rules.d/${rule##*/}"
	udev_rules=yes
done
if [ "$udev_rules" = yes ]; then
	udevadm control --reload-rules
	udevadm trigger
fi
for rule in deploy/polkit/*.rules; do
	[ -e "$rule" ] || continue
	install -m 0644 "$rule" "/etc/polkit-1/rules.d/${rule##*/}"
done

if [ "$udev_rules" = yes ]; then
	udevadm settle
fi
%[11]s
install -d -m 0755 "$prefix" "$prefix/bin"
install -m 0644 %[6]s/project.toml "$prefix/project.toml"
for daemon in %[2]s; do
	install -m 0755 "$bin_dir/$daemon" "$prefix/bin/$daemon"
done
for unit in %[7]s; do
	install -m 0644 "%[6]s/$unit.service" "/etc/systemd/system/$unit.service"
done
# A bundle or make install provides connectd built from the project's
# Amarconnect version, so the broker matches its daemons.
if [ -x "$bin_dir/connectd" ]; then
	install -D -m 0755 "$bin_dir/connectd" %[8]s
elif [ ! -x %[8]s ]; then
	echo "warning: %[8]s is missing; install connectd there before starting connectd.service" >&2
fi
systemctl daemon-reload
echo "Installed. Start with: systemctl enable --now %[9]s"
echo "After an upgrade, restart the changed units with systemctl restart."
`, system.Prefix, list(daemons), list(groups), unitGroup, list(users), unitsDir, list(unitNames), system.Connectd, list(services), rootNotice.String(), deviceGrants.String(), fullCheck)
	return []byte(b.String())
}

// shellQuote wraps a value in single quotes for POSIX sh.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
