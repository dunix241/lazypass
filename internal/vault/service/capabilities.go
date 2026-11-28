package service

import "lazypass/internal/vault"

// Operations describes available workflows. Native preflight still decides
// whether an individual target, destination, or ownership change is allowed.
type Operations struct {
	vault.Capabilities
	Rename, PlannedDelete, EntryTransfer, FolderTransfer, Recovery bool
	CreateEntry, CreateFolder, RemoveFolder, DeleteFolder          bool
	NativeCodes                                                    bool
}

func (s Service) Operations() Operations {
	var ops Operations
	if s.Provider == nil {
		return ops
	}
	ops.Capabilities = s.Provider.Capabilities()
	_, ops.NativeCodes = s.Provider.(vault.CodeGenerator)
	_, ops.CreateEntry = s.Provider.(vault.EntryCreator)
	_, ops.CreateFolder = s.Provider.(vault.FolderCreator)
	_, ops.RemoveFolder = s.Provider.(vault.FolderRemover)
	_, ops.DeleteFolder = s.Provider.(vault.FolderDeleter)
	ops.RemoveFolder, ops.DeleteFolder = ops.Delete && ops.RemoveFolder, ops.Delete && ops.DeleteFolder
	_, ops.Rename = s.Provider.(vault.Renamer)
	_, ops.PlannedDelete = s.Provider.(vault.PlannedDeleter)
	ops.PlannedDelete = ops.Delete && ops.PlannedDelete
	_, ops.EntryTransfer = s.Provider.(vault.EntryTransfer)
	_, ops.FolderTransfer = s.Provider.(vault.FolderTransfer)
	_, ops.Recovery = s.Provider.(vault.TransferRecoveryProvider)
	return ops
}
