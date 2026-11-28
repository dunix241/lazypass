package vault

import "strings"

// Valid vault paths cannot contain NUL, so local names never shadow native keys.
const nativeItemPrefix = "item\x00"

func IsNativeItemIdentity(key string) bool { return strings.HasPrefix(key, nativeItemPrefix) }

// NodeIdentity is scoped to the owning provider/account. Browser folders retain
// location identity: an item's aliases may be unified, but container placements
// must remain independently selectable.
func NodeIdentity(node Node) string {
	if node.Kind == FolderNode {
		return "folder\x00" + node.ObjectScope + "\x00" + node.Path.String()
	}
	if node.ObjectID != "" {
		return nativeItemPrefix + node.ObjectScope + "\x00" + node.ObjectID
	}
	return node.Path.String()
}
