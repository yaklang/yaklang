#!/bin/sh
# Regenerates the binary fixtures used by the java_decompiler tests.
#
# Requires a JDK (javac 9+ for --release 8, and jar). Run from anywhere:
#
#   sh testdata/build-fixtures.sh
#
# java_encoding/EncodingProbe.class is the source of truth for the probe
# bytes. It is committed with --release 8 so the modified-UTF-8 constants
# stay stable; the script only recompiles it when it is missing.
set -eu

cd "$(dirname "$0")"

JAVAC=${JAVAC:-javac}
JAR=${JAR:-jar}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

class_file=java_encoding/EncodingProbe.class
if [ ! -f "$class_file" ]; then
  "$JAVAC" -encoding UTF-8 --release 8 -d "$work/classes" java_encoding/EncodingProbe.java
  class_file="$work/classes/EncodingProbe.class"
fi

# encoding-probe.jar: exactly one class entry, no manifest.
mkdir -p "$work/encoding-probe"
cp "$class_file" "$work/encoding-probe/EncodingProbe.class"
"$JAR" --create --no-manifest --file encoding-probe.jar -C "$work/encoding-probe" .

# dep.jar: nested archive used inside source-view.jar and dirroot/lib.
mkdir -p "$work/dep"
cp "$class_file" "$work/dep/EncodingProbe.class"
"$JAR" --create --no-manifest --file "$work/dep.jar" -C "$work/dep" .

# source-view.jar: a real .java next to its .class, plus a nested jar.
mkdir -p "$work/source-view/lib"
cp "$class_file" "$work/source-view/EncodingProbe.class"
printf 'public class EncodingProbe {\n    public static final String CHINESE = "中文字符串常量";\n}\n' \
  > "$work/source-view/EncodingProbe.java"
cp "$work/dep.jar" "$work/source-view/lib/dep.jar"
"$JAR" --create --file source-view.jar -C "$work/source-view" .

# aifix-view.jar: the tree Yakit renders, inner classes, resources and a
# nested jar.
mkdir -p "$work/aifix-view/com/example" "$work/aifix-view/lib"
cp "$class_file" "$work/aifix-view/com/example/Outer.class"
cp "$class_file" "$work/aifix-view/com/example/Outer\$Inner.class"
printf 'notes\n' > "$work/aifix-view/com/example/notes.txt"
cp "$work/dep.jar" "$work/aifix-view/lib/dep.jar"
"$JAR" --create --file aifix-view.jar -C "$work/aifix-view" .

# dirroot: a directory code source with a loose class and a nested jar.
mkdir -p dirroot/lib
cp "$class_file" dirroot/EncodingProbe.class
cp "$work/dep.jar" dirroot/lib/dep.jar
