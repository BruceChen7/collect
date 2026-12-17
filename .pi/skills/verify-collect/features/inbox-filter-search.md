# Inbox filtering and search

The inbox combines items from all sources in one unified list without source filters or source labels. A user can narrow the list by status, search title/body, see a clear empty state, and clear filters to restore the list.

## Sub-features

- `inbox-search-match` typing `SQLite` under the `全部条目` status finds the demo item `Hacker News 今日热帖：SQLite 成为个人知识库引擎`.
- `status-filter` choosing a status chip (e.g. `星标`) refreshes the list without any source tabs.
- `search-empty` searching `SQLite` while `星标` is selected shows `没有符合条件的条目` and a `清除筛选` button.
- `empty-clear` pressing `清除筛选` clears the query and resets the status to `未读`, restoring matching demo items.

## How to get to it (user POV)

- Launch Collect: the main window is titled `collect` and shows `COLLECT` / `统一收藏箱`, the sidebar search field (`id=search`), status tabs (`id=chipTabs`), and the item list (`id=items`).
- Type in the sidebar search field to filter the list.
- Choose a status chip above the list to filter by status.

## Driving it with auto.py

Preconditions:

- `VERIFY_RUN` and `VERIFY_SKILL` are exported.
- The run was launched with `launch.py` and `doctor.py` reports healthy.
- The default `未读` chip is active and the search field is empty.

- **Search match.** Choose `全部条目` and enter `SQLite` in the search field. Run `"$VERIFY_SKILL/scripts/auto.py" press "id:chipTabs >> text:全部条目"`, `"$VERIFY_SKILL/scripts/auto.py" type id:search "SQLite" --clear`, and `"$VERIFY_SKILL/scripts/auto.py" wait "text:SQLite 成为个人知识库引擎" --timeout-ms 10000`. The snapshot/find output contains the item title in the list. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/inbox-filter-search/01-search-match.png`.
- **Status filter.** With the query still `SQLite`, choose the `星标` status chip. Run `"$VERIFY_SKILL/scripts/auto.py" press "id:chipTabs >> text:星标"`. Because no starred demo item matches `SQLite`, the list shows its empty state.
- **Empty state.** Wait for the empty message and capture it. Run `"$VERIFY_SKILL/scripts/auto.py" wait "text:没有符合条件的条目" --timeout-ms 5000` and `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/inbox-filter-search/02-empty-state.png`. The snapshot contains `没有符合条件的条目`, `换个状态，或清除搜索词。`, and a `清除筛选` button.
- **Clear filters.** Press `清除筛选`. Run `"$VERIFY_SKILL/scripts/auto.py" press "text:清除筛选"` and `"$VERIFY_SKILL/scripts/auto.py" wait "text:Designing Interfaces That Feel Native" --timeout-ms 10000`. The status returns to `未读`, the search field is empty, and unread demo items are visible again. Capture `"$VERIFY_SKILL/scripts/auto.py" screenshot evidence/inbox-filter-search/03-after-clear.png`.
- **Proof.** Keep `transcript.jsonl` plus the three screenshots; the screenshots and snapshots identify the `collect` window, the search text, the empty state, and the restored list.

## Gotchas

- Launch starts a background RSS poll that may add RSS items and change sidebar status/counts. Never assert global item counts or the sidebar status text in this feature; use unique demo titles and the list's empty state.
- Filtering does not change the current selection. The detail pane can still show the previously selected item while the list is filtered or empty; do not use absence of text in the whole-window snapshot as proof of a filter. Use the visible empty state and list-scoped selectors.
- Selecting an item marks it read; under the default `未读` chip it leaves the list while its detail remains visible. That is expected and is not an empty-search bug.
- `清除筛选` resets query and chip (`未读`) together. If the run was mutated by an earlier recipe, start a fresh launch instead of relying on this reset.
