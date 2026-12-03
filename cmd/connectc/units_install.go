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
	before=$(cat "$conf" 2>/dev/null || true)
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
		rmdir "$dropin" 2>/dev/null || true
	fi
	[ "$before" = "$(cat "$conf" 2>/dev/null || true)" ] || mark "$unit"
}

manifest=$prefix/install-manifest
# The manifest lists what install.sh put on this system, one "KIND VALUE" line
# each: unit, file, and the user and group accounts it created.
previous() {
	awk -v kind="$1" '$1 == kind { sub(/^[^ ]+ /, ""); print }' "$manifest" 2>/dev/null || true
}
installed=
record() {
	installed="$installed$1
"
}
changed=
mark() {
	case " $changed " in
	*" $1 "*) ;;
	*) changed="$changed $1" ;;
	esac
}
# put SOURCE DEST MODE [UNIT]... installs SOURCE at DEST unless DEST already
# has the same contents, and then marks each UNIT for a restart.
put() {
	src=$1
	dest=$2
	mode=$3
	shift 3
	record "file $dest"
	if cmp -s "$src" "$dest"; then
		chmod "$mode" "$dest"
		put_changed=no
		return
	fi
	install -D -m "$mode" "$src" "$dest"
	put_changed=yes
	for u in "$@"; do
		mark "$u"
	done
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

upgrade=no
[ ! -f "$manifest" ] || upgrade=yes

getent group %[4]s >/dev/null || groupadd --system %[4]s
record "group %[4]s"
# udev ignores a rule whose group does not exist, so create those groups first.
for group in $(sed -n 's/.*GROUP:\{0,1\}="\([^"]*\)".*/\1/p' deploy/udev/*.rules 2>/dev/null | sort -u); do
	if ! getent group "$group" >/dev/null; then
		groupadd --system "$group"
		record "group $group"
	fi
done
nologin=$(command -v nologin || echo /bin/false)
for user in %[5]s; do
	if ! id -u "$user" >/dev/null 2>&1; then
		useradd --system --gid %[4]s --no-create-home --home-dir /nonexistent --shell "$nologin" "$user"
		record "user $user"
	fi
done
# Keep accounts that an earlier install created, so uninstall.sh still lists them.
for kind in user group; do
	for name in $(previous $kind); do
		case "
$installed" in
		*"
$kind $name
"*) ;;
		*) record "$kind $name" ;;
		esac
	done
done

# Stop and remove units that an earlier install added and the project no longer has.
for unit in $(previous unit); do
	case " %[7]s " in
	*" $unit "*) continue ;;
	esac
	echo "Removing $unit.service, which the project no longer has"
	if [ -e "/etc/systemd/system/$unit.service" ]; then
		systemctl disable --now "$unit.service"
	fi
	rm -f "/etc/systemd/system/$unit.service" "/etc/systemd/system/$unit.service.d/50-amarconnect-devices.conf"
	rmdir "/etc/systemd/system/$unit.service.d" 2>/dev/null || true
done
for unit in %[7]s; do
	record "unit $unit"
done

udev_changed=no
while IFS= read -r path; do
	if [ -n "$path" ] && [ ! -e "deploy/udev/${path##*/}" ]; then
		rm -f "$path"
		udev_changed=yes
	fi
done <<EOF
$(previous file | grep '^/etc/udev/rules\.d/' || true)
EOF
for rule in deploy/udev/*.rules; do
	[ -e "$rule" ] || continue
	put "$rule" "/etc/udev/rules.d/${rule##*/}" 0644
	[ "$put_changed" = no ] || udev_changed=yes
done
if [ "$udev_changed" = yes ]; then
	udevadm control --reload-rules
	udevadm trigger
	udevadm settle
fi
for rule in deploy/polkit/*.rules; do
	[ -e "$rule" ] || continue
	put "$rule" "/etc/polkit-1/rules.d/${rule##*/}" 0644
done
%[11]s
install -d -m 0755 "$prefix" "$prefix/bin"
put %[6]s/project.toml "$prefix/project.toml" 0644 %[7]s
put %[6]s/uninstall.sh "$prefix/uninstall.sh" 0755
for daemon in %[2]s; do
	put "$bin_dir/$daemon" "$prefix/bin/$daemon" 0755 "$daemon"
done
for unit in %[7]s; do
	put "%[6]s/$unit.service" "/etc/systemd/system/$unit.service" 0644 "$unit"
done
# A bundle or make install provides connectd built from the project's
# Amarconnect version, so the broker matches its daemons. Without one, a
# connectd from an earlier install stays.
if [ -x "$bin_dir/connectd" ]; then
	put "$bin_dir/connectd" %[8]s 0755 %[13]s
elif previous file | grep -Fqx %[8]s; then
	record "file %[8]s"
elif [ ! -x %[8]s ]; then
	echo "warning: %[8]s is missing; install connectd there before starting connectd.service" >&2
fi

# Remove files from an earlier install that this one did not install.
while IFS= read -r path; do
	[ -n "$path" ] || continue
	case "
$installed" in
	*"
file $path
"*) ;;
	*)
		echo "Removing $path, which the project no longer has"
		rm -f "$path"
		;;
	esac
done <<EOF
$(previous file)
EOF
systemctl daemon-reload
printf '# Written by install.sh. uninstall.sh removes what it lists.\n%%s' "$installed" >"$manifest.tmp"
mv "$manifest.tmp" "$manifest"

if [ -n "$changed" ]; then
	units=
	for unit in $changed; do
		units="$units $unit.service"
	done
	# try-restart leaves stopped units stopped.
	systemctl try-restart $units
	echo "Updated:$units (restarted if running)"
else
	echo "Nothing changed."
fi
if [ "$upgrade" = no ]; then
	echo "Installed. Start with: systemctl enable --now %[9]s"
fi
echo "Uninstall with: sudo sh $prefix/uninstall.sh"
`, system.Prefix, list(daemons), list(groups), unitGroup, list(users), unitsDir, list(unitNames), system.Connectd, list(services), rootNotice.String(), deviceGrants.String(), fullCheck, brokerUnit)
	return []byte(b.String())
}

// shellQuote wraps a value in single quotes for POSIX sh.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// renderUninstall removes what install.sh recorded in its manifest, so it also
// covers units and files from earlier versions of the project.
func renderUninstall(system projectconfig.Systemd) []byte {
	var b strings.Builder
	b.WriteString(unitsHeader)
	fmt.Fprintf(&b, `# Removes what install.sh installed, as listed in its manifest. install.sh
# copies this script to %[1]s/uninstall.sh. Run it as root.
# Service users and groups stay, because files and udev rules may still refer
# to them; the script prints the commands that remove them.
set -eu
prefix=%[1]s
manifest=$prefix/install-manifest
entries() {
	awk -v kind="$1" '$1 == kind { sub(/^[^ ]+ /, ""); print }' "$manifest"
}

if [ "$(id -u)" -ne 0 ]; then
	echo "uninstall.sh must run as root" >&2
	exit 1
fi
if [ ! -f "$manifest" ]; then
	echo "$manifest is missing; nothing to uninstall" >&2
	exit 1
fi

units=
for unit in $(entries unit); do
	[ ! -e "/etc/systemd/system/$unit.service" ] || units="$units $unit.service"
done
[ -z "$units" ] || systemctl disable --now $units
udev=no
while IFS= read -r path; do
	[ -n "$path" ] || continue
	case $path in
	/etc/udev/rules.d/*) udev=yes ;;
	esac
	rm -f "$path"
done <<EOF
$(entries file)
EOF
for unit in $(entries unit); do
	rm -f "/etc/systemd/system/$unit.service.d/50-amarconnect-devices.conf"
	rmdir "/etc/systemd/system/$unit.service.d" 2>/dev/null || true
done
systemctl daemon-reload
if [ "$udev" = yes ]; then
	udevadm control --reload-rules
	udevadm trigger
fi
users=$(entries user)
groups=$(entries group)
rm -f "$manifest"
rmdir "$prefix/bin" 2>/dev/null || true
if rmdir "$prefix" 2>/dev/null; then
	echo "Uninstalled."
else
	echo "Uninstalled. $prefix has other files, so it stays."
fi
if [ -n "$users$groups" ]; then
	echo "install.sh created these accounts; remove them once nothing uses them:"
	for user in $users; do
		echo "  userdel $user"
	done
	for group in $groups; do
		echo "  groupdel $group"
	done
fi
`, system.Prefix)
	return []byte(b.String())
}
