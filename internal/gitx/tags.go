package gitx

// Tags on the remote: sending one, and deleting one there. Both go to the
// remote a push of the current branch would, or to the one Push would pick
// for a branch with no upstream. The tag is named in full on both sides, so a
// branch of the same name is never touched.

// tagRemote is the remote tags go to.
func tagRemote(dir string) (string, error) {
	if remote, _, ok := PushTarget(dir); ok {
		return remote, nil
	}
	return pushRemote(dir, "<branch>")
}

// PushTag sends tag name to the remote. A tag the remote has at another
// commit is refused, as git refuses it.
func PushTag(dir, name string) (string, error) {
	remote, err := tagRemote(dir)
	if err != nil {
		return "", err
	}
	ref := "refs/tags/" + name
	return runVerbose(dir, "push", "--no-follow-tags", remote, ref+":"+ref)
}

// DeleteRemoteTag deletes tag name on the remote, and says which remote.
func DeleteRemoteTag(dir, name string) (string, error) {
	remote, err := tagRemote(dir)
	if err != nil {
		return "", err
	}
	if _, err := runVerbose(dir, "push", "--no-follow-tags", remote, ":refs/tags/"+name); err != nil {
		return "", err
	}
	return remote, nil
}
