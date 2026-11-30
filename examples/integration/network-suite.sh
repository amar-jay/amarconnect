#!/bin/sh
set -eu

script_dir=$(dirname "$0")
sh "$script_dir/network-scenario.sh" direct
sh "$script_dir/network-scenario.sh" derp
