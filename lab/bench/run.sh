#!/bin/sh
# Executed inside the disposable database container only.
set -eu
cd /tmp/bench
psql -Xq -U postgres -v ON_ERROR_STOP=1 -f seed.sql
pgbench --version
for control in cpu.max memory.max; do
    if test -r "/sys/fs/cgroup/$control"; then
        echo "$control $(cat "/sys/fs/cgroup/$control")"
    fi
done
set -- -U bench_reader -n -M prepared -c 50 -j 2 \
    -f list.sql@30 -f details.sql@35 -f upstream.sql@20 -f graph.sql@15 postgres
echo 'Warm up (10 s)'
pgbench -T 10 "$@"
echo 'Measure (60 s)'
pgbench -T 60 -l --log-prefix=transactions "$@"
# pgbench records latency in microseconds and the script number in column 4.
awk 'NF<6 || $3 !~ /^[0-9]+$/ {exit 1} {print $3,$4}' transactions.* > samples
sort -n samples > ordered
awk '
    NR==FNR {n[$2]++; n[4]++; next}
    function sample(k) {
        i[k]++
        if (i[k]==int((n[k]*95+99)/100)) p95[k]=$1
        if (i[k]==int((n[k]*99+99)/100)) p99[k]=$1
    }
    {sample($2); sample(4)}
    END {
        split("list details upstream graph overall", label, " ")
        for (k=0;k<=4;k++) {
            if (!n[k] || i[k]!=n[k]) exit 1
            printf "%-10s count=%d p95=%.3fms p99=%.3fms\n", label[k+1], n[k], p95[k]/1000, p99[k]/1000
        }
    }' ordered ordered
