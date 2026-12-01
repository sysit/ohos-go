#!/bin/sh
# sign.sh self-signs an OpenHarmony ELF binary on the host.
#
# A signature is necessary where the target checks it, but it is not
# sufficient: HarmonyOS 7.0 refuses exec from /data/local/tmp and from app
# data directories regardless (verified on HED-AL00, see
# docs/go-upgrade-guide.md §4.5).
#
#	sign.sh file.so            # sign in place
#	OHOS_SIGN_JAR=... sign.sh f
#
# The tool is the OHOS SDK's host build, toolchains/lib/binary-sign-tool.jar.
# It needs a JVM: JAVA_HOME, or DevEco Studio's bundled JBR, is used.
#
# Why this exists: binaries built with GOOHOS_SIGN=1 (or signed by this
# script) satisfy domains that do enforce a signature, and are the form the
# device-side toolchain produces. See docs/ohos-1.26.7-review.md §3.1.
set -eu

if [ $# -lt 1 ]; then
	echo "usage: sign.sh <elf>..." >&2
	exit 2
fi

if [ -z "${OHOS_SIGN_JAR:-}" ]; then
	if [ -n "${OHOS_SDK:-}" ]; then
		OHOS_SIGN_JAR="$OHOS_SDK/toolchains/lib/binary-sign-tool.jar"
	else
		OHOS_SIGN_JAR="/Applications/DevEco-Studio.app/Contents/sdk/default/openharmony/toolchains/lib/binary-sign-tool.jar"
	fi
fi
[ -f "$OHOS_SIGN_JAR" ] || { echo "sign.sh: no signing tool at $OHOS_SIGN_JAR (set OHOS_SIGN_JAR or OHOS_SDK)" >&2; exit 2; }

if [ -n "${JAVA_HOME:-}" ] && [ -x "$JAVA_HOME/bin/java" ]; then
	JAVA="$JAVA_HOME/bin/java"
elif [ -x "/Applications/DevEco-Studio.app/Contents/jbr/Contents/Home/bin/java" ]; then
	JAVA="/Applications/DevEco-Studio.app/Contents/jbr/Contents/Home/bin/java"
elif command -v java >/dev/null 2>&1; then
	JAVA=java
else
	echo "sign.sh: no java found (set JAVA_HOME; DevEco bundles one under Contents/jbr)" >&2
	exit 2
fi

for f in "$@"; do
	[ -f "$f" ] || { echo "sign.sh: no such file: $f" >&2; exit 2; }
	"$JAVA" -jar "$OHOS_SIGN_JAR" sign -selfSign 1 -inFile "$f" -outFile "$f" >/dev/null
	chmod 755 "$f"
	echo "signed $f"
done
