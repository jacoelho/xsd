# Prints the output of one adapter, "version<TAB>verdict<TAB>message", as the row of the
# validator named by key: "key<TAB>version<TAB>verdict<TAB>message" on one line. The message
# is everything after the second tab, as the provider reported it. Output without both
# tabs, or with a line break before the second, is no row: the run fails.
#
# Paths become relative to XSD_ORACLE_ROOT, so a row is identical on every machine:
# file://ROOT/, file:ROOT/ and ROOT/ are removed, then a bare ROOT becomes ".". File URIs
# percent-encode the root (RFC 3986 section 2.1), so its encoded form is removed first.
#
# The white space around the message is dropped, then CR, LF and TAB become visible
# symbols: they are the discriminator in end-of-line and whitespace cases. The message of
# an error verdict keeps only its first line, so no stack trace, which names source lines
# and can end at a depth that varies, enters a row.
#
# Run under LC_ALL=C so every rule works on bytes.
function replace(s, from, to,    out, i) {
    out = ""
    while ((i = index(s, from)) > 0) {
        out = out substr(s, 1, i - 1) to
        s = substr(s, i + length(from))
    }
    return out s
}

function encoded(s,    out, i, c) {
    out = ""
    for (i = 1; i <= length(s); i++) {
        c = substr(s, i, 1)
        out = out (c ~ /[A-Za-z0-9._~\/-]/ ? c : sprintf("%%%02X", code[c]))
    }
    return out
}

function strip(s, r) {
    s = replace(s, "file://" r "/", "")
    s = replace(s, "file:" r "/", "")
    s = replace(s, r "/", "")
    return replace(s, r, ".")
}

function field(    i, f) {
    i = index(rest, "\t")
    f = substr(rest, 1, i - 1)
    if (i == 0 || f ~ /[\r\n]/) {
        print "row.awk: output of " key " is not version<TAB>verdict<TAB>message" > "/dev/stderr"
        exit 1
    }
    rest = substr(rest, i + 1)
    return f
}

BEGIN {
    for (i = 1; i < 256; i++) code[sprintf("%c", i)] = i
    root = ENVIRON["XSD_ORACLE_ROOT"]
    encodedRoot = encoded(root)
}

{ rest = NR == 1 ? $0 : rest "\n" $0 }

END {
    version = field()
    verdict = field()
    message = strip(strip(rest, encodedRoot), root)
    sub(/^[ \t\r\n]+/, "", message)
    sub(/[ \t\r\n]+$/, "", message)
    if (verdict == "error") sub(/[ \t]*[\r\n].*/, "", message)
    gsub(/\r/, "␍", message)
    gsub(/\n/, "␊", message)
    gsub(/\t/, "␉", message)
    print key "\t" version "\t" verdict "\t" message
}
