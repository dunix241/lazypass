package bitwarden

import "lazypass/internal/vault"

func (*Provider) DeleteBehavior(path vault.Path) vault.DeleteBehavior {
	return vault.DeleteBehavior{Collection: true, RequirePlan: len(path) > 0 && path[0] == "Organizations"}
}
