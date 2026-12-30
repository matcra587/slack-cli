---
slug: format-msg
title: "Choose a Slack message format"
description: "Use Slick to format Slack messages with code fences, charts, tables, cards, layouts, carousels, tasks or progress plans. Preview and verify the blocks."
when_to_use: "A new message, scheduled post, reply or edit needs a specific visual format."
commands: ["slick message send", "slick reply", "slick message edit"]
aliases: ["format_msg"]
---

## Decide

Choose the simplest format that preserves the requested information. Use the
same body options for a send, scheduled send, reply or edit.

| Reader needs | Options | Example body |
| --- | --- | --- |
| Code with a language | Default Markdown | A fenced code block with `python` after the opening fence |
| Parts of a whole | `--chart pie --title Checks` | `{"Passed":46,"Failed":2}` |
| Category comparison | `--chart bar --title Packages` | `{"Linux":24,"Windows":12}` |
| A trend | `--chart line --title Checks` or `--chart area --title Checks` | `[{"label":"Mon","Passed":46},{"label":"Tue","Passed":48}]` |
| Sortable rows | `--table --title Checks --page-size 5` | `[{"Suite":"Unit","Passed":48}]` |
| A short summary | `--card` | `{"title":"Release","body":"Ready to test"}` |
| Collapsible details | `--display container --title Build` | `{"Tests":"Passed","Package":"Ready"}` |
| Side-by-side groups | `--display layout --title Release` | `[{"Packages":"Linux 24\nWindows 12","Times":"Unit 3m\nBuild 45s"}]` |
| Browsable cards | `--display carousel` | `[{"title":"Linux"},{"title":"Windows"}]` |
| One task | `--display task` | `{"id":"test","title":"Run tests","status":"in_progress"}` |
| A checklist | `--display plan --title Release` | `[{"id":"test","title":"Run tests","status":"complete"}]` |

### Input limits

*   **Charts** accept titles up to 50 characters and labels and series names up to 20. Give a pie chart 1–12 positive values. For other charts, use 1–20 categories. For multiple series, give each row a unique `label` and the same 1–12 numeric fields.
*   **Tables** take 1–200 rows with the same keys and types, up to 20 columns and 20,000 characters including headers. The first row sets column order. Optional `--page-size` sets 1–100 rows per page.
*   **Cards** accept up to 150 characters each for `title` and `subtitle`, and 200 each for `body` and `subtext`. Supply the title once, in JSON or with `--title`. Pair an HTTPS `image_url` with `alt_text`. A carousel takes 1–10 cards.
*   **Containers** take up to 10 fields. **Layouts** take 1–5 rows of 1–3 cells. Use two labelled groups per row in narrow threads. Mobile stacks them in order.
*   **Plans** take 1–50 tasks. Use unique, stable IDs. Slick assigns IDs by position if you omit them.

Use `--blocks` with a raw Block Kit array for mixed block types, intentional
mentions, status tags, highlights or colour swatches. Confirm the intended audience
before including a real mention. Markdown keeps Slack mention syntax literal.

## Run

1.  Choose one body source. Use `--message` for short input, `--file` for a
    saved body or `--file -` for stdin. For data formats, supply one JSON document.
2.  Preview the exact command with `--dry-run --output=json`. Replace the sample
    channel with the intended destination.

    ```sh
    slick message send --channel C123 --chart pie --title Checks --message '{"Passed":46,"Failed":2}' --dry-run --output=json
    ```

3.  Require `ok=true` and `data.dry_run=true`. Check the target and every label,
    value and status in `data.message.blocks` for data or raw input.
    Scheduled previews put the blocks in `data.blocks`. For default Markdown
    check the source text. Report the values as supplied. A preview cannot
    establish Slack's chart colours or final appearance. Stop here for a
    preview request.
4.  For an authorised post or edit, remove `--dry-run` and run the command once.

### Send Python code

Use a language name on the opening fence and real newlines. Single quotes
keep the shell from interpreting the backticks.

````sh
slick message send --channel C123 --dry-run --output=json --message '```python
print("Hello, world!")
```'
````

Check the source in `data.message.text`. After delivery, look for a
`rich_text_preformatted` element with `language` set to `python` in history.

### Create and update a progress plan

Preview the initial plan with the review notes in progress.

```sh
slick message send --channel C123 --display plan --title Release \
  --message '[{"id":"test","title":"Run tests","status":"complete"},{"id":"notes","title":"Prepare review notes","status":"in_progress"}]' \
  --dry-run --output=json
```

After an authorised send succeeds, replace the sample channel and timestamp
below with the exact `data.message.channel` and `data.message.ts` strings from
the live receipt. Never use the preview timestamp `dry-run`.

When the notes are ready, preview an edit with the full list. Keep both IDs
and change only the second task's status. Valid statuses are `in_progress`,
`complete` and `error`.

```sh
slick message edit --channel C123 --timestamp 1746284582.123456 --display plan --title Release \
  --message '[{"id":"test","title":"Run tests","status":"complete"},{"id":"notes","title":"Prepare review notes","status":"complete"}]' \
  --dry-run --output=json
```

After the approved edit, read back the original message and check each
`task_id` and `status` in `data.messages[].blocks[].tasks`.

```sh
slick history list --channel C123 --since 1746284582.123456 --until 1746284582.123456 --inclusive --output=json
```

For a threaded plan, add `--thread <parent-ts>` and use the reply timestamp
for both bounds. Match the reply by `ts` because the result can also include
the parent. A rich edit adds an **Edited** footer even with
`--no-attribution`. Check the plan and its task IDs separately from the footer.

## Save

Keep `data.message.channel` and `data.message.ts` as strings. For a scheduled
send, keep `data.channel` and `data.scheduled_message_id` until delivery.

## Preconditions

Use the intended workspace and destination. For a reply, use the parent
timestamp. For an edit, use the exact timestamp of a message the active
identity owns. Previewing validates composition locally. Slack checks
permissions on delivery.

## Recover

| Symptom | Cause | Next |
| --- | --- | --- |
| Validation failed with exit 4 | Invalid data or flag combination | Check the limits and supply one JSON document without duplicate keys. A .json filename cannot make YAML syntax valid. Keep the format flag when retrying so the source stays private. |
| `block_mismatch` on edit | Slack rejected the new block type | Check the original type and follow `slick agent guide edit-msg --section Recover`. |
| Post or edit has an uncertain result | The acknowledgement or output failed | Check channel or thread history before any retry. For a schedule, check the pending list. |

## Next

To verify a delivered message, run `slick agent guide read-history` and match
the exact channel and timestamp. Compare `data.messages[].blocks` with the
preview. Check the Slack client for visual appearance.
