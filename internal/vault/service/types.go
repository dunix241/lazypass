package service

import (
	"slices"
	"strings"
	"sync"

	"lazypass/internal/vault"
)

// TypeCache remembers decrypted type metadata, never entry values.
type TypeCache struct {
	mu    sync.RWMutex
	types map[string]vault.EntryType
	paths map[string]string
}

func (c *TypeCache) forget(node vault.Node) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	path := node.Path.String()
	if node.Kind == vault.EntryNode {
		key := vault.NodeIdentity(node)
		if known, ok := c.paths[path]; ok && node.ObjectID == "" {
			key = known
		}
		delete(c.types, key)
		for location, identity := range c.paths {
			if identity == key {
				delete(c.paths, location)
			}
		}
		return
	}
	// Remote container descendants can have independent IDs and browser paths.
	for key := range c.types {
		if vault.IsNativeItemIdentity(key) {
			delete(c.types, key)
		}
	}
	for location, key := range c.paths {
		if vault.IsNativeItemIdentity(key) || strings.HasPrefix(location, path+"/") {
			delete(c.types, key)
			delete(c.paths, location)
		}
	}
}

func (c *TypeCache) remember(entry vault.Entry) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.types == nil {
		c.types = make(map[string]vault.EntryType)
		c.paths = make(map[string]string)
	}
	key := vault.NodeIdentity(vault.Node{Path: entry.Path, Kind: vault.EntryNode, ObjectID: entry.ObjectID, ObjectScope: entry.ObjectScope})
	c.types[key] = entry.Type
	c.paths[entry.Path.String()] = key
}

func (c *TypeCache) decorate(nodes []vault.Node) []vault.Node {
	if c == nil {
		return nodes
	}
	nodes = slices.Clone(nodes)
	c.mu.RLock()
	defer c.mu.RUnlock()
	for i := range nodes {
		if nodes[i].Kind != vault.EntryNode || nodes[i].TypeKnown {
			continue
		}
		if kind, ok := c.types[vault.NodeIdentity(nodes[i])]; ok {
			nodes[i].EntryType = kind
			nodes[i].TypeKnown = true
		}
	}
	return nodes
}

func (c *TypeCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.types = nil
	c.paths = nil
}
