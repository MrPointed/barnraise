//go:build !unix

package toolinstall

// oNoFollow is 0 where the system has no O_NOFOLLOW; O_EXCL still refuses
// a path that already exists, symlink or not.
const oNoFollow = 0
