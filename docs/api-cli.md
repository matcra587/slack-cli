---
description: "Discover Slack Web API methods and call them with saved workspace authentication."
---

# Slack API commands

Use `slick api` for published Slack methods without a dedicated task command.
Method discovery works offline without authentication:

```sh
slick api methods conversations. --output=json
slick api describe conversations.history --output=json
```

The catalog describes arguments, scopes, pagination, and execution restrictions.
It does not prove that your workspace or token can use a method.

## Call a method

Authenticated calls use the selected workspace’s credentials. Public methods
`api.test` and `blocks.validate` skip credential lookup and send no token. Repeat `--field` for
string parameters, or use `--input` for a JSON object with typed values.

```sh
slick api call users.info --field user=U1234567890 --output=json
slick api call conversations.history --input request.json --output=json
```

For [`blocks.validate`](https://docs.slack.dev/reference/methods/blocks.validate/),
supply exactly one of `blocks`, `message` or `view`. Validation sends the payload
to Slack. Add `--dry-run` to check the parameters locally without submitting it.

```sh
printf '%s\n' '{"blocks":[{"type":"divider"}]}' | slick api call blocks.validate --input=-
```

Use `--input=-` to read JSON from stdin. Input is limited to 4 MiB. Credential
parameters are rejected; keep credentials out of arguments and input files.
Responses retain Slack's native JSON under `data.response` in envelope mode.

Methods that can change Slack state require `--force`. Use `--dry-run` to
validate a request and inspect its parameters without contacting Slack or
resolving credentials:

```sh
slick api call chat.postMessage --field channel=C1234567890 \
  --field 'text=Release checks passed.' --dry-run --output=json
```

Before a write to a workspace with a saved team ID, slick checks the effective
token with `auth.test`. A missing or different team ID stops the write.
Generic calls never retry automatically, including mutations and rate limits.
Methods with unsupported authentication, transport, or response requirements
are rejected before sending a request. Discovery marks methods requiring an
app-level token or a forbidden credential parameter as unavailable.

## Pagination and response files

In human terminal sessions, paginated calls show the current page through
[terminal status](index.md#terminal-status).

`--paginate` fetches pages only for reviewed read methods with documented
pagination. `--max-pages` defaults to 10 and accepts 1 through 1000.
Responses are limited to 8 MiB per call and 64 MiB of JSON across pages.

```sh
slick api call conversations.list --paginate --max-pages=5 --output=json
```

Paginated results include `pages`, `completed_pages`, and `complete`. A bounded
result preserves `next_cursor` or `next_page` when more results remain. If a
later request fails, the error includes completed-page and resume metadata;
the invocation fails instead of reporting partial success.

For `search.all`, Slick follows both files and messages until both collections
finish. For `team.accessLogs` use `count` and `page` for classic pagination
or `limit` and `cursor` for cursor pagination. Keep the two schemes separate.

Both `--input` and `--output-file` require a nonblank value when supplied.
Use `--output-file` to save a response in a new private file. Existing paths
are refused. Methods classified as returning sensitive data require this flag.
The normal result contains a file receipt instead of the response body.
Failed requests remove their newly created output file. Output-write failures
use exit 8; inspect the remote outcome before retrying a mutation.
