# Spec Delta

## ADDED Requirements

### Requirement: Tool Categories Chosen In The MCP URL
The MCP endpoint SHALL accept a `categories` query parameter, a comma-separated list of tool category names. Every request made through that URL SHALL see the named categories, together with `core`, in `tools/list` and as active in `list_tool_categories`, without a `set_tool_filter` call.

#### Scenario: Categories requested in the URL
- **WHEN** a client connects to `/mcp?categories=admin` and sends `tools/list` as its first request after `initialize`
- **THEN** the list contains every core tool and every admin tool, including `sync_to_github`, and no tool from any other category

#### Scenario: Reconnecting keeps the categories
- **WHEN** a client reconnects through the same URL and starts a new session
- **THEN** its first `tools/list` again contains the categories named in the URL

#### Scenario: All categories
- **WHEN** the parameter is `categories=all`
- **THEN** `tools/list` contains every registered tool

#### Scenario: No parameter
- **WHEN** a client connects to `/mcp` without the parameter
- **THEN** it sees only the core tools, as before

### Requirement: Invalid Category Names In The URL Are Ignored
Category names in the `categories` parameter that the server does not know SHALL be ignored, and the request SHALL still succeed with the known names applied.

#### Scenario: Unknown name
- **WHEN** a client connects to `/mcp?categories=admin,nonsense`
- **THEN** `tools/list` contains the core and admin tools, and the request does not fail

### Requirement: URL Categories Combine With Session Filters
Categories from the URL SHALL stay visible for the whole session. Categories a session activates with `set_tool_filter` or by calling a tool SHALL be added to them.

#### Scenario: set_tool_filter after a URL category
- **WHEN** a client connected with `categories=admin` calls `set_tool_filter` with `["aim"]`
- **THEN** `tools/list` contains the core, admin and aim tools

### Requirement: URL Categories Grant No Access
The `categories` parameter SHALL only shape the tool list. It SHALL NOT change which tools a credential may call, and a read-only credential SHALL NOT see write tools in any category named in the URL.

#### Scenario: Read-only credential with authoring in the URL
- **WHEN** a read-only credential connects with `categories=authoring`
- **THEN** `tools/list` contains no write tool, and calling a write tool is refused as before
