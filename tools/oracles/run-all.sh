#!/bin/sh
# In-image entrypoint. Usage: run-all INSTANCE SCHEMA...; INSTANCE is "" for a schema-only run.
# Runs each adapter in a fresh process and prints one tab-separated row per validator. An
# adapter prints its message as its provider reports it; row.awk owns what a row holds of it.
#
# A row depends only on the image and the files under XSD_ORACLE_ROOT: two runs of one image
# on the same files print the same rows. So an adapter reports an unexpected provider failure
# as its type and message, and runs with every seed its runtime would draw at random fixed.
set -eu

[ $# -ge 2 ] && [ -n "${XSD_ORACLE_ROOT:-}" ] && [ -n "${XSD_ORACLE_TIMEOUT:-}" ] || {
    echo "usage: XSD_ORACLE_ROOT=DIR XSD_ORACLE_TIMEOUT=SECONDS run-all INSTANCE SCHEMA..." >&2
    exit 2
}

row() {
    key=$1
    shift
    err=/tmp/$key.stderr
    rc=0
    out=$(timeout "$XSD_ORACLE_TIMEOUT" "$@" 2>"$err") || rc=$?
    if [ "$rc" -eq 124 ]; then
        out="?	error	timed out after ${XSD_ORACLE_TIMEOUT}s"
    elif [ "$rc" -ne 0 ] || [ -z "$out" ]; then
        out="?	error	exit $rc: $(sed -n '/[^[:space:]]/{p;q;}' "$err")"
    fi
    printf '%s\n' "$out" | LC_ALL=C awk -v key="$key" -f /opt/oracles/row.awk
}

printf 'oracle\tversion\tverdict\tmessage\n'
row xerces java -cp /opt/oracles/xerces/xercesImpl.jar:/opt/oracles/xerces XercesOracle "$@"
row dotnet dotnet /opt/oracles/dotnet/DotnetOracle.dll "$@"
row xmlschema env PYTHONHASHSEED=0 PYTHONPATH=/opt/oracles/xmlschema/lib python3.10 -s /opt/oracles/xmlschema/oracle.py "$@"
row libxml2 /opt/oracles/libxml2/oracle.sh "$@"
