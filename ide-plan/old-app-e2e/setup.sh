# A fresh old-app install and profile.
S=$(dirname "$0")
rm -rf $S/run $S/install
mkdir -p $S/run/appdata/flockdeck $S/run/localappdata $S/run/home $S/run/tmp $S/install
cp $S/oldbuild/flockdeck.exe $S/oldbuild/flockdeck-chat.exe $S/install/
for p in alpha beta; do mkdir -p $S/run/projects/$p && git -C $S/run/projects/$p init -q; done
J() { cygpath -w "$1" | sed 's/\\/\\\\/g'; }
cat > $S/run/appdata/flockdeck/remote.json <<JSON
{"relay":"https://relay.flockdeck.ai","hostId":"h_fake_e2e","accountId":"a_fake_e2e","token":"fake-token-e2e-not-real","name":"e2e-pc","enabled":true}
JSON
cat > $S/run/appdata/flockdeck/projects.json <<JSON
[{"root":"$(J $S/run/projects/alpha)","lastUsed":"2026-12-08T10:00:00Z","name":"Alpha"},
 {"root":"$(J $S/run/projects/beta)","lastUsed":"2026-12-07T10:00:00Z"}]
JSON
