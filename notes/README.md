# notes

An example plugin that declares one ontology entity.

`notes.go` registers a `Note` entity with the `ontology` plugin. The example
writes no handlers: the `ontology` plugin serves the table, the `/api/data/notes`
REST routes, the catalog and menu entry, and the MCP tools from the declaration
alone.

## Requires

This plugin needs the `ontology` plugin. Its `Describe` returns
`Requires: []string{"ontology"}`, so compose both and mount `ontology` first.

## Try it

```bash
GOWORK=off go build ./... && GOWORK=off go test ./... -race
```

The tests prove the declaration is valid, the entity is served, the menu entry
carries its owner, and turning the plugin off removes its surface.

## Write your own

See the plugin guide at <https://docs.octarq.org/writing-a-plugin/>.
