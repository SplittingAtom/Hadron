#!/bin/sh
# The benchmark results that the chart's CronJob has kept in its namespace, oldest first.
#
#   sh test/bench/collect.sh -n <namespace>              print the names, then each results.json
#   sh test/bench/collect.sh --to <folder> -n <namespace>   save each as <folder>/<run>.json
#
# Everything but --to goes to kubectl as it is, so --context and --kubeconfig work. It changes
# nothing in the cluster. A file that is there already is left alone and not named, so with the same
# folder every time the output is what is new. Each file is what `hadron bench send` takes; a run that
# is sent twice is stored once.
set -eu

to=
if [ "${1:-}" = --to ]; then
	to=${2:?--to needs a folder}
	shift 2
	mkdir -p "$to"
fi

names=$(kubectl get configmaps "$@" -l app.kubernetes.io/component=bench-results \
	--sort-by=.metadata.creationTimestamp -o name)
[ -n "$names" ] || { echo "no results are waiting" >&2; exit 0; }

for name in $names; do
	if [ -z "$to" ]; then
		echo "# $name" >&2
		kubectl get "$name" "$@" -o 'jsonpath={.data.results\.json}'
		continue
	fi
	file=$to/${name#*/}.json
	[ ! -e "$file" ] || continue
	kubectl get "$name" "$@" -o 'jsonpath={.data.results\.json}' > "$file.part"
	mv "$file.part" "$file"
	echo "$file"
done
