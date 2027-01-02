#!/bin/sh
# Saves the benchmark results that the chart's CronJob has kept in its namespace, each as
# <folder>/<run>.json, and prints the names of the new files, oldest first.
#
#   sh test/bench/collect.sh <folder> -n <namespace>
#
# Everything after the folder goes to kubectl as it is, so --context and --kubeconfig work. It changes
# nothing in the cluster, and leaves a file alone that is there already. Each file is what
# `hadron bench send` takes; a run that is sent twice is stored once.
set -eu

case "${1:-}" in "" | -*) echo "usage: sh test/bench/collect.sh <folder> [kubectl flags]" >&2; exit 2 ;; esac
to=$1
shift
mkdir -p "$to"

names=$(kubectl get configmaps "$@" -l app.kubernetes.io/component=bench-results \
	--sort-by=.metadata.creationTimestamp -o name)
[ -n "$names" ] || { echo "no results are waiting" >&2; exit 0; }

for name in $names; do
	file=$to/${name#*/}.json
	[ ! -e "$file" ] || continue
	kubectl get "$name" "$@" -o 'jsonpath={.data.results\.json}' > "$file.part"
	mv "$file.part" "$file"
	echo "$file"
done
