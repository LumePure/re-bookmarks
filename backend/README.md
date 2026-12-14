# ReMarks Classification Backend

Local Go service for durable bookmark evidence jobs. It keeps long-running provider calls and API keys outside the browser extension while the extension remains responsible for bookmark review and movement.

## Provider order

1. Firecrawl: scrape, then search when scrape evidence is insufficient.
2. Jina Reader: scrape.
3. Tavily: search, then extract the best result.
4. Exa: search, then load contents for the best result.
5. Local bounded HTML metadata fetch.

Multiple keys are comma-separated. All configured keys for a provider remain in that provider tier before the resolver advances to the next tier.

## Configuration

The service reads process environment variables and never writes credentials to disk.

| Variable | Required | Default |
| --- | --- | --- |
| `REMARKS_BACKEND_TOKEN` | Yes | none |
| `REMARKS_LISTEN_ADDR` | No | `127.0.0.1:17891` |
| `REMARKS_DB_PATH` | No | `data/remarks-classification.db` |
| `FIRECRAWL_API_KEYS` | No | none |
| `JINA_API_KEYS` | No | anonymous Jina Reader |
| `TAVILY_API_KEYS` | No | none |
| `EXA_API_KEYS` | No | none |
| `REMARKS_AI_ENDPOINT` | For classification | none |
| `REMARKS_AI_API_KEY` | For classification | none |
| `REMARKS_AI_MODEL` | For classification | none |

Only loopback IP listen addresses are accepted.

## Run

```powershell
cd backend
$env:REMARKS_BACKEND_TOKEN = "replace-with-a-long-random-token"
$env:FIRECRAWL_API_KEYS = "fc-key-one,fc-key-two"
$env:JINA_API_KEYS = "jina-key"
$env:TAVILY_API_KEYS = "tvly-key"
$env:EXA_API_KEYS = "exa-key"
$env:REMARKS_AI_ENDPOINT = "https://your-provider.example/v1/chat/completions"
$env:REMARKS_AI_API_KEY = "your-classification-key"
$env:REMARKS_AI_MODEL = "your-classification-model"
go run ./cmd/remarks-backend
```

## API

Create a job with 1-300 bookmarks:

```http
POST /v1/jobs
X-Remarks-Token: replace-with-a-long-random-token
Content-Type: application/json

{
  "bookmarks": [
    {
      "id": "123",
      "title": "Example",
      "url": "https://example.com",
      "path": ["Inbox"]
    }
  ]
}
```

Process a bounded checkpoint and then read its durable status:

```http
POST /v1/jobs/{jobID}/run
X-Remarks-Token: replace-with-a-long-random-token
Content-Type: application/json

{"limit": 20}
```

```http
GET /v1/jobs/{jobID}
X-Remarks-Token: replace-with-a-long-random-token
```

Classify resolved inputs with the original ReMarks strategy:

```http
POST /v1/classify
X-Remarks-Token: replace-with-a-long-random-token
Content-Type: application/json

{
  "inputs": [
    {
      "id": "123",
      "title": "Example",
      "domain": "example.com",
      "path": "Inbox",
      "sanitizedUrl": "https://example.com/",
      "metadata": {
        "available": true,
        "title": "Example page",
        "description": "Example description"
      }
    }
  ],
  "options": {
    "allowNestedFolders": true,
    "maxNestingLevel": 3,
    "maxTopLevelFolders": 8,
    "maxSubfoldersPerFolder": 4,
    "existingFolderPaths": [["💻 技术开发", "AI与智能体"]],
    "habitProfile": {
      "promptHint": "优先复用现有分类。",
      "preferredTopLevelFolders": ["💻 技术开发"],
      "folderRules": [],
      "avoidRules": []
    }
  }
}
```

The classifier uses progressive routing with at most 10 bookmarks per model request and retains learned preference hints. A dedicated `PromptRouter` rewrites every downstream request from the locked parent path and its immediate children. Each level is a fresh stateless request and cannot see sibling branches, descendant names, previous reasons, confidence, or response text. A legal selection is locked and later levels cannot challenge it. Only leaf paths are emitted. When TypeSafe Jev is selected, each Choice question compares exactly two direct siblings under the locked parent; the backend asks independent pair questions, groups at most 64 binary questions in one API request, and aggregates their probabilities in code. A close or contradictory top-two comparison defers the bookmark for review. When both extracted body and search description are absent, the backend defers without asking Jev to guess from a URL. Other AI providers retain their own current-level prompts. Pairwise Jev requests can be much slower than a single multi-option request, so benchmark throughput before processing a large archive.

After the main route reaches a leaf, a separate stateless audit request checks whether the frozen evidence supports the final path. Audit results are advisory (`supported`, `uncertain`, or `incorrect`) and include confidence, reason, and an optional valid suggested path. They are stored in knowledge JSONL and never overwrite the HTML category selected by the main route.

The experiment command generates two coordinated artifacts per group:

- Netscape bookmark HTML with the rebuilt title, `TAGS`, `<DD>` description, category, evidence provider, and content hash.
- JSONL knowledge records containing the structured description, full tags, classification path, stored evidence body/search description, hash, truncation state, and generation model.

Page evidence is normalized and persisted up to 256 KiB per bookmark. The classifier prioritizes a bounded excerpt of extracted page body (for GitHub, the repository About section when available), then uses the fetched page description/title as secondary evidence. The metadata generator receives a bounded body prompt while JSONL retains the full persisted evidence. A body or search description remains usable when a page title is unavailable.

The backend keeps the original bookmark title locally for review, HTML/knowledge records, and generation fallback. It excludes that title and the original folder path from classification and audit AI requests; metadata generation also omits the original title. Firecrawl, Tavily, and Exa search queries use a URL without query/hash/userinfo instead of the saved title. Older search cache entries pointing at another host or GitHub repository are not used as AI evidence; `remarks-cache-refetch` writes a separate repaired cache without overwriting the original. TypeSafe currently uses branch descriptions but does not automatically inject the profile's older broad folder rules, which scored worse on the reviewed 50-item benchmark. Metadata generation uses `deepseek-v4.1-flash`.

Each completed item includes normalized evidence and each failed item retains its failure message. Restarting the process resets interrupted `processing` items to `pending`; completed items are not claimed again.

## Current boundary

This slice resolves and persists page evidence and exposes the ReMarks classification strategy through `/v1/classify`. The experiment CLI additionally generates enhanced bookmark HTML and knowledge JSONL. The browser extension is not wired to these endpoints yet, so its current UI still invokes the existing extension service.
