package scim

// Discovery endpoints (RFC 7644 section 4).

func (h *Handler) spConfig() map[string]any {
	return map[string]any{
		"schemas":          []string{schemaSPConfig},
		"documentationUri": "https://github.com/clbi/ProWiki/blob/main/docs/deployment.md",
		"patch":            map[string]any{"supported": true},
		"bulk":             map[string]any{"supported": false, "maxOperations": 0, "maxPayloadSize": 0},
		"filter":           map[string]any{"supported": true, "maxResults": maxCount},
		"changePassword":   map[string]any{"supported": false},
		"sort":             map[string]any{"supported": false},
		"etag":             map[string]any{"supported": false},
		"authenticationSchemes": []map[string]any{{
			"type": "oauthbearertoken", "name": "Bearer token", "primary": true,
			"description": "A provisioning token created under Administration > Users > Provisioning (SCIM)",
		}},
		"meta": map[string]any{"resourceType": "ServiceProviderConfig", "location": h.location("ServiceProviderConfig", "")},
	}
}

func (h *Handler) resourceTypeList() []any {
	return []any{
		map[string]any{"schemas": []string{schemaResourceType}, "id": "User", "name": "User", "endpoint": "/Users", "schema": SchemaUser,
			"meta": map[string]any{"resourceType": "ResourceType", "location": h.location("ResourceTypes", "User")}},
		map[string]any{"schemas": []string{schemaResourceType}, "id": "Group", "name": "Group", "endpoint": "/Groups", "schema": SchemaGroup,
			"meta": map[string]any{"resourceType": "ResourceType", "location": h.location("ResourceTypes", "Group")}},
	}
}

func (h *Handler) resourceTypes(id string) any {
	list := h.resourceTypeList()
	for _, rt := range list {
		if rt.(map[string]any)["id"] == id {
			return rt
		}
	}
	return listResponse(list, len(list), 1)
}

func attr(name, typ string, required bool, extra map[string]any) map[string]any {
	a := map[string]any{"name": name, "type": typ, "multiValued": false, "required": required, "caseExact": false,
		"mutability": "readWrite", "returned": "default", "uniqueness": "none"}
	for k, v := range extra {
		a[k] = v
	}
	return a
}

func (h *Handler) schemaList() []any {
	return []any{
		map[string]any{"schemas": []string{schemaSchema}, "id": SchemaUser, "name": "User", "description": "User account",
			"attributes": []any{
				attr("userName", "string", true, map[string]any{"uniqueness": "server"}),
				attr("displayName", "string", false, nil),
				attr("name", "complex", false, map[string]any{"subAttributes": []any{attr("formatted", "string", false, nil),
					attr("givenName", "string", false, nil), attr("familyName", "string", false, nil)}}),
				attr("emails", "complex", false, map[string]any{"multiValued": true, "subAttributes": []any{attr("value", "string", false, nil),
					attr("type", "string", false, nil), attr("primary", "boolean", false, nil)}}),
				attr("active", "boolean", false, nil),
				attr("externalId", "string", false, map[string]any{"caseExact": true}),
			},
			"meta": map[string]any{"resourceType": "Schema", "location": h.location("Schemas", SchemaUser)}},
		map[string]any{"schemas": []string{schemaSchema}, "id": SchemaGroup, "name": "Group", "description": "Group",
			"attributes": []any{
				attr("displayName", "string", true, map[string]any{"uniqueness": "server"}),
				attr("members", "complex", false, map[string]any{"multiValued": true, "subAttributes": []any{
					attr("value", "string", false, map[string]any{"mutability": "immutable"}), attr("display", "string", false, map[string]any{"mutability": "readOnly"})}}),
				attr("externalId", "string", false, map[string]any{"caseExact": true}),
			},
			"meta": map[string]any{"resourceType": "Schema", "location": h.location("Schemas", SchemaGroup)}},
	}
}

func (h *Handler) schemas(id string) any {
	list := h.schemaList()
	for _, s := range list {
		if s.(map[string]any)["id"] == id {
			return s
		}
	}
	return listResponse(list, len(list), 1)
}
