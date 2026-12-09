# Runs a command in the throwaway profile: a clean environment (no FLOCKDECK_*
# or PERCH_* pane variables), temp config directories, no claude on PATH, and
# every non-loopback request sent to the refusing proxy.
R=$(dirname "$0")/run
W() { cygpath -w "$1"; }
exec env -i \
  SystemRoot='C:\Windows' SYSTEMDRIVE=C: windir='C:\Windows' ComSpec='C:\Windows\System32\cmd.exe' PATHEXT='.COM;.EXE;.BAT;.CMD' \
  PATH="/c/Windows/System32:/c/Windows:/c/Program Files/Git/cmd" \
  APPDATA="$(W $R/appdata)" LOCALAPPDATA="$(W $R/localappdata)" USERPROFILE="$(W $R/home)" HOME="$(W $R/home)" \
  TEMP="$(W $R/tmp)" TMP="$(W $R/tmp)" \
  HTTP_PROXY=http://127.0.0.1:18778 HTTPS_PROXY=http://127.0.0.1:18778 \
  FLOCKDECK_NO_OPEN=1 ${EXTRA} "$@"
