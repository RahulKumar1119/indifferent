# TXT2Video (Indifferent)

**TXT2Video** is the AI video studio behind [indifferent.fun](https://indifferent.fun). It turns plain text, written stories and long recordings into publish-ready video:

- **Quiz films** — upload a `.txt` file of multiple-choice questions and get a narrated 1920×1080 MP4 with answer reveals, transitions and optional channel branding.
- **AI Shorts** — upload a video or audio file of 30 seconds to 1 hour (up to 2 GB) and get up to three ranked 1080×1920 clips with burned-in captions and face-aware framing.
- **Story to video**: paste a short story and get a narrated 1080×1920 MP4 of up to 90 seconds. A model plans the scenes, you confirm a stock photo or clip from Pexels or Pixabay for each one, and Amazon Polly narrates it in the story's own language.
- **Watermark tool** — add a watermark to an image entirely in the browser; nothing is uploaded to a server.
- **Infographic maker**: 20 templates (key points, steps, comparisons, timelines, charts from your own numbers, flow charts, mind maps), draggable icons and shapes, three sizes, and PNG, JPG or PDF download. It runs entirely in the browser; the draft is kept in local storage. Fonts for Latin, Cyrillic, Greek, Devanagari and Gujarati are self-hosted (SIL Open Font License).
- **Merge videos**: join up to 20 videos (MP4, MOV, WebM) and photos (JPG, PNG, WebP) into one MP4, in any order, with a choice of shape (original, 9:16, 1:1, 16:9, 4:5), a blurred background, bars or a crop for clips of another shape, 720p or 1080p, an optional crossfade and a music track. It runs entirely in the browser with FFmpeg.wasm in a Web Worker; clips that already match are joined without re-encoding.
- **Video to GIF**: cut up to 20 seconds from an MP4, MOV, WebM, MKV or M4V video (up to 500 MB) into an animated GIF, at 240 to 720 pixels wide, 5 to 15 frames per second and 0.5× to 2× speed. It runs entirely in the browser with FFmpeg.wasm in a Web Worker, in two passes (a palette for the clip, then the GIF); nothing is uploaded.

One account holds every quiz project, shorts job and story video, with progress, previews, thumbnails and downloads in one place. Output is ready for YouTube, Shorts, Reels or any other platform.

**Live:** https://indifferent.fun

**Stack:** Angular 20 · Go 1.26 · AWS Step Functions · ECS Fargate · Amazon Polly · Transcribe · Bedrock

## Contents

- [What it does](#what-it-does)
- [Architecture](#architecture)
- [Quiz film pipeline](#quiz-film-pipeline)
- [AI Shorts pipeline](#ai-shorts-pipeline)
- [Story to video pipeline](#story-to-video-pipeline)
- [AI thumbnails pipeline](#ai-thumbnails-pipeline)
- [Authentication and sessions](#authentication-and-sessions)
- [Data model](#data-model)
- [Features](#features)
- [Supported TXT formats](#supported-txt-formats)
- [Limits and output specifications](#limits-and-output-specifications)
- [Tech stack](#tech-stack)
- [Project structure](#project-structure)
- [Getting started](#getting-started)
- [Configuration](#configuration)
- [Deployment](#deployment)
- [API endpoints](#api-endpoints)
- [Testing and code quality](#testing-and-code-quality)
- [Security notes](#security-notes)
- [License](#license)

## What it does

Four products share one account and one asset bucket:

| Product | Input | Output |
|---|---|---|
| **Quiz films** | A TXT file of multiple-choice questions | A 1920×1080 MP4 with narrated questions, answer highlights and transitions |
| **AI Shorts Generator** | A video or audio file (30 seconds to 1 hour, up to 2 GB) | Up to three 1080×1920 clips with burned-in captions and subject-aware cropping |
| **Story to video** | A short story (30 to 5,000 characters) | A narrated 1080×1920 MP4 of up to 90 seconds, with the stock photos and clips you chose, scene by scene |
| **Watermark tool** | An image, in the browser | A watermarked image. Nothing is uploaded to a server |
| **Infographic maker** | Your text, numbers and icons, in the browser | A PNG, JPG or one-page PDF at 1080×1920, 1080×1080 or 1920×1080. Nothing is uploaded to a server |
| **Merge videos** | Up to 20 videos and photos (500 MB, 10 minutes), in the browser | One H.264 and AAC MP4 at 720p or 1080p. Nothing is uploaded to a server |
| **Video to GIF** | One video (MP4, MOV, WebM, MKV, M4V, up to 500 MB), in the browser | A looping GIF of up to 20 seconds, up to 720 pixels wide. Nothing is uploaded to a server |

Projects are unified: one project holds quiz configuration, linked shorts jobs and saved watermark preferences. Everything is visible on the project page across logins, and a shorts history page lists every job newest-first.
Story plans and story videos belong to the account, not to a project. Each plan is saved on its own, and each video is made from one confirmed plan.

## Architecture

TXT2Video is a serverless Go backend behind an Angular SPA. Long-running work runs in Step Functions; CPU-heavy video work runs on ECS Fargate, while short stages run as Lambda functions.

```mermaid
flowchart TB
    subgraph Browser["Browser"]
        UI["Angular 20 SPA / PWA<br/>Tailwind CSS 4 · GSAP · Three.js"]
        WATERMARK["Watermark tool<br/>client-side canvas only"]
        INFOGRAPHIC["Infographic maker<br/>client-side only, draft in local storage"]
        MERGE["Merge videos<br/>FFmpeg.wasm in a Web Worker"]
        GIF["Video to GIF<br/>FFmpeg.wasm in a Web Worker"]
    end

    subgraph Edge["Hosting and edge"]
        AMP["Amplify Hosting<br/>indifferent.fun + prerendered SEO pages"]
        APIGW["API Gateway<br/>REST API + custom domain"]
    end

    subgraph Compute["Compute"]
        API["api Lambda<br/>Go router · auth · presigning"]
        SFN["Step Functions<br/>quiz · shorts · thumbnails · story state machines"]
        LAMBDAS["Pipeline Lambdas<br/>parser · slidegen · narrator<br/>statusupdater · notifier<br/>shorts-transcribe · shorts-rank"]
        RENDERER["renderer Lambda<br/>container image + FFmpeg"]
        FARGATE["ECS Fargate / Fargate Spot<br/>shorts-render · story-render · thumbnails"]
    end

    subgraph Data["State and storage"]
        DDB[("DynamoDB<br/>users · projects · sessions · stock cache")]
        S3[("S3<br/>indifferent-fun-assets")]
    end

    subgraph Stock["Stock media"]
        STOCKLIB["Pexels and Pixabay<br/>photo and clip search and files"]
    end
    subgraph AWS["AWS AI and messaging"]
        POLLY["Amazon Polly"]
        TRANSCRIBE["Amazon Transcribe"]
        BEDROCK["Amazon Bedrock"]
        REKOG["Amazon Rekognition"]
        SES["Amazon SES"]
    end

    UI --> AMP
    UI -->|"JSON over HTTPS + Bearer JWT"| APIGW
    UI -->|"presigned PUT / GET"| S3
    APIGW --> API
    API --> DDB
    API --> S3
    API -->|"StartExecution"| SFN

    SFN --> LAMBDAS
    SFN --> RENDERER
    SFN --> FARGATE

    LAMBDAS --> POLLY
    LAMBDAS --> TRANSCRIBE
    LAMBDAS --> BEDROCK
    LAMBDAS --> SES
    LAMBDAS --> S3
    LAMBDAS --> DDB

    RENDERER --> S3
    RENDERER --> DDB

    FARGATE --> REKOG
    FARGATE --> BEDROCK
    FARGATE --> S3
    FARGATE --> DDB
    API -->|"story plans"| BEDROCK
    API -->|"stock search"| STOCKLIB
    FARGATE -->|"story narration"| POLLY
    FARGATE -->|"download chosen files"| STOCKLIB
```

### Component responsibilities

| Component | Runtime | Responsibility |
|---|---|---|
| `api` | Lambda (Go) | REST routing, JWT auth, OAuth/password login, project, shorts and story CRUD, presigned upload/download URLs, stock-media search, story planning with Bedrock, starting Step Functions executions |
| `parser` | Lambda (Go) | Detects the TXT format and extracts questions, options and correct answers into structured JSON in S3 |
| `slidegen` | Lambda (Go, 1024 MB) | Renders question and answer slides as 1920×1080 PNGs using the selected design (palette, type scale and layout) |
| `narrator` | Lambda (Go) | Synthesizes question and answer narration with Amazon Polly, one MP3 per slide |
| `renderer` | Lambda container + FFmpeg | Composites slides and audio into the final MP4 and writes a thumbnail |
| `statusupdater` | Lambda (Go) | Persists pipeline status transitions and output keys in DynamoDB |
| `notifier` | Lambda (Go) | Sends a best-effort completion/failure email through SES; never fails the job |
| `marketingfeedback` | Lambda (Go) | Receives SES complaints about promotional email from an SNS topic and unsubscribes the account that complained (#370). Job notifications are not affected |
| `campaigns` | Lambda (Go) | Sends due promotional email (#370) every 5 minutes from an EventBridge rule. Opt-in only, re-checked at send time; off unless `CAMPAIGNS_MODE` is `allowlist` or `live`. No API route |
| `shorts-transcribe` | Lambda (Go) | Starts and polls Amazon Transcribe jobs, then normalizes the transcript to S3 |
| `shorts-rank` | Lambda (Go) | Asks a Bedrock model for the most engaging moments and validates the returned segments |
| `shorts-render` | ECS Fargate / Fargate Spot | Reframes, captions and renders one 9:16 clip per task |
| `story-render` | ECS Fargate / Fargate Spot | Copies the chosen stock files into the bucket, narrates each scene with Polly, renders the 9:16 video with FFmpeg, and writes its own progress and end state on the job record. A restarted task skips the scenes already copied |
| `thumbnails` | ECS Fargate / Fargate Spot | Extracts frames, scores them, calls Rekognition and Bedrock, and draws three thumbnail concepts |
| `templatepreview` | Go tool | Generates preview images for the slide designs used by the landing page and API |
| `storypipeline` | Go tool | Prints the story state machine definition with its placeholders filled in, so `deploy/setup-storyvideo.sh` deploys what the tests check |
| `storydashboard` | Go tool | Prints the CloudWatch dashboard for the Story video success metrics, for `deploy/setup-story-metrics.sh` |

Each processing stage (ParseTXT, GenerateSlides, Narrate, Render) retries twice with exponential backoff (`IntervalSeconds` 3–10, `BackoffRate` 2.0). Every stage catches `States.ALL` and routes to `MarkFailed`; notification states catch their own errors so an email failure cannot change the job outcome.

## Quiz film pipeline

Source: [`backend/internal/pipeline/statemachine.json`](backend/internal/pipeline/statemachine.json)

```mermaid
flowchart LR
    START([StartExecution]) --> S1["UpdateStatus<br/>parsing"]
    S1 --> PARSE["ParseTXT"]
    PARSE --> S2["UpdateStatus<br/>generating_slides"]
    S2 --> SLIDES["GenerateSlides"]
    SLIDES --> S3["UpdateStatus<br/>narrating"]
    S3 --> NARRATE["Narrate<br/>Polly"]
    NARRATE --> S4["UpdateStatus<br/>rendering"]
    S4 --> RENDER["Render<br/>FFmpeg"]
    RENDER --> DONE["MarkCompleted"]
    DONE --> NOTIFY["NotifyCompleted"]
    NOTIFY --> END([End])

    PARSE -. error .-> FAIL["MarkFailed"]
    SLIDES -. error .-> FAIL
    NARRATE -. error .-> FAIL
    RENDER -. error .-> FAIL
    FAIL --> NOTIFYFAIL["NotifyFailed"]
    NOTIFYFAIL --> END
```

**Stages**

1. **ParseTXT** — auto-detects numbered, bulleted or tabbed input; extracts questions, options and all correct answers; records skipped lines as warnings.
2. **GenerateSlides** — renders a question slide and an answer-reveal slide per question as 1920×1080 PNGs. Designs: `classic`, `modern`, `education`, `dark`, `minimal`, `neon`.
3. **Narrate** — reads the question, options and answer with Amazon Polly. Supported voices: Joanna, Matthew, Amy, Brian, Aditi.
4. **Render** — builds the MP4 with FFmpeg: H.264 video at 30 fps, AAC audio at 128 kbps, 1920×1080, with logo/branding overlays when configured.
5. **MarkCompleted** — stores `videoKey` and `thumbnailKey` on the project and sets status `completed`.
6. **MarkFailed** — stores the failure reason and sets status `failed`.
7. **NotifyCompleted / NotifyFailed** — sends the configured email notification if the user has a verified email and has not opted out.

## AI Shorts pipeline

Source: [`backend/internal/shorts/pipeline/statemachine.json`](backend/internal/shorts/pipeline/statemachine.json)

```mermaid
flowchart TB
    START([StartExecution]) --> T0["UpdateStatus<br/>transcribing"]
    T0 --> T1["StartTranscription"]
    T1 --> WAIT["Wait 5s"]
    WAIT --> POLL["CheckTranscription"]
    POLL --> DONE{"Transcription<br/>state?"}
    DONE -->|IN_PROGRESS| WAIT
    DONE -->|FAILED| FAIL["MarkFailed"]
    DONE -->|COMPLETED| VIDEO{"Video source?"}

    VIDEO -->|mp4 / mov| THUMBS["Start thumbnails execution<br/>fire and forget"]
    VIDEO -->|audio| RANK0["UpdateStatus<br/>ranking"]
    THUMBS --> RANK0

    RANK0 --> RANK["Rank moments<br/>Bedrock"]
    RANK --> SEGMENTS{"Any segments?"}
    SEGMENTS -->|no| FAIL
    SEGMENTS -->|yes| R0["UpdateStatus<br/>rendering"]

    R0 --> MAP["Map over clips<br/>max concurrency 3"]
    MAP --> SPOT["RenderOnSpot<br/>Fargate Spot"]
    SPOT -. Spot failure .-> DEMAND["RenderOnDemand<br/>Fargate"]
    DEMAND -. failure .-> FAIL
    SPOT --> COMPLETE["MarkCompleted"]
    DEMAND --> COMPLETE
    COMPLETE --> NOTIFY["NotifyCompleted"]
    NOTIFY --> END([End])
```

**Stages**

1. **Transcribe** — Amazon Transcribe runs with word-level timestamps using the requested language: `auto` (identify among `en-US`, `en-IN`, `hi-IN`), or an explicit `en-US`/`en-IN`/`hi-IN` chosen from the upload form. The raw output and a normalized transcript are written to S3. Job names are deterministic (`shorts-<jobId>`), so retries are idempotent; a stale failed job is deleted and restarted.
2. **Thumbnails (optional)** — for `.mp4`/`.mov` sources, a separate thumbnails state machine starts alongside ranking. It is fire-and-forget: thumbnails never delay or fail the clips.
3. **Rank** — the transcript is condensed to one line per block (about 360 lines for a one-hour file instead of thousands of word tokens) and sent to Bedrock. Ranking defaults to Moonshot Kimi K3 (`global.moonshotai.kimi-k3`); `RANKING_MODEL=nova` or `claude` selects Amazon Nova Pro or Claude 3.5 Sonnet. The response is validated for boundaries, overlap, duration and rank before use.
4. **Render** — up to three clips, each 30–90 seconds, are rendered in parallel on Fargate Spot. If Spot cannot start or the task fails, the same clip falls back to on-demand Fargate.
5. **Reframe and caption** — clips are 1080×1920 at 30 fps. Rekognition samples up to eight frames per clip and the crop window follows the median face center. When no face is usable, a blur-fill fit keeps the whole frame visible over a blurred background. Captions are burned in as SRT or ASS; presets are `bold` (legacy default), `minimal`, `karaoke` (word sweep) and `clean`. Caption size, colors and alignment can be overridden per job.
6. **Complete** — the job stores its clips, boundaries and edits; `MarkCompleted` writes them and triggers the email notification.

Audio-only sources skip thumbnails and are rendered on a solid 1080×1920 canvas.

## Story to video pipeline
Source: [`backend/internal/storyjob/pipeline/statemachine.json`](backend/internal/storyjob/pipeline/statemachine.json). The record, the stages and what was and was not checked are in [`backend/internal/storyjob/README.md`](backend/internal/storyjob/README.md).
```mermaid
flowchart TB
    START([StartExecution]) --> SPOT["RunOnSpot<br/>story-render on Fargate Spot<br/>20 minute timeout"]
    SPOT -. retry up to twice .-> SPOT
    SPOT -. retries spent or timeout .-> DEMAND["RunOnDemand<br/>Fargate, one attempt"]
    SPOT --> READ["ReadJob<br/>consistent read of the job record"]
    DEMAND --> READ
    DEMAND -. failure .-> MARK["MarkFailed"]
    READ --> ENDED{"How did it end?"}
    ENDED -->|completed| OK["NotifyCompleted"]
    ENDED -->|failed| BAD["NotifyFailed"]
    ENDED -->|still running| MARK
    ENDED -->|gone| GONE([Gone])
    MARK --> BAD
    OK --> END([End])
    BAD --> END
```
The diagram leaves out the second read after `MarkFailed`, which keeps a job that finished in the meantime from being reported as failed.

**Stages**
1. **Plan** (in the API, before any job exists): the story goes to Bedrock and comes back as 2 to 10 scenes of at most 90 seconds in all, each with narration, a length, a visual description and stock-search keywords. The plan is saved as a `STORYPLAN#` item. The user edits narration and chooses, replaces or removes each scene's picture from a Pexels or Pixabay search. Saves carry the plan's `revision`, so two tabs cannot overwrite each other.
2. **Make the video**: `POST /story-videos` checks the confirmed plan (every scene has a picture, the language can be narrated, the voice can read it), writes a `STORYVIDEO#` record, starts the state machine and answers `202`. Nothing is spent on a plan that cannot be rendered.
3. **Copy** (`preparing`): for each scene the asset is looked up again, because provider links expire, downloaded under the stock layer's checks, measured with ffprobe and stored under `storyvideo-work/<userId>/<jobId>/`. Each copy is recorded on the job as it finishes, so a restarted task skips the scenes already stored. A stock file host that answers `429` is waited out: three quick tries, then waits of 20, 40 and 80 seconds, with at most 4 minutes of waiting per job. If it still refuses, the task exits as retryable and the state machine runs it again after a longer wait.
4. **Narrate** (`narrating`): Polly makes the voice and the word timings for each scene, in the story's own language (English or Hindi). The audio's length is measured from the file, and the whole video is checked against 90 seconds before any rendering starts.
5. **Render** (`rendering`): FFmpeg lays the scenes out with their narration and burned-in captions as a 1080×1920 H.264 + AAC MP4 at 30 fps, and the file is stored at `storyvideo/<userId>/<jobId>/video.mp4`.
6. **Finish**: a task exits `0` even when the job failed, so it is not retried, and the state machine therefore reads the job record to find out how it ended. It then sends the notification email. Working files expire after 7 days, and the finished video stays until the user deletes it.

Spot failures are retried twice, 60 and 120 seconds apart. The gap is long on purpose: a throttled file host holds off for minutes, and a task restarted at once only meets the same throttle.
## AI thumbnails pipeline

Source: [`backend/internal/shorts/pipeline/thumbnails.json`](backend/internal/shorts/pipeline/thumbnails.json)

```mermaid
flowchart LR
    START([StartExecution]) --> EXTRACT["Extract frames<br/>FFmpeg"]
    EXTRACT --> SELECT["Score and select<br/>sharpness · lighting · contrast<br/>faces and labels via Rekognition"]
    SELECT --> ANALYZE["Analyze<br/>Bedrock vision + transcript"]
    ANALYZE --> PLAN["Plan three concepts<br/>face · subject · creative"]
    PLAN --> DRAW["Render JPEGs<br/>16:9 or 9:16"]
    DRAW --> SAVE["Save results<br/>DynamoDB + S3"]
    SAVE --> END([End])

    EXTRACT -. Spot failure .-> RETRY["GenerateOnDemand<br/>Fargate"]
    RETRY --> SAVE
```

- Video frames are probed and extracted at planned intervals, then filtered by local measurements (sharpness, lighting, contrast) and deduplicated.
- Rekognition `DetectFaces` and `DetectLabels` add faces and objects; generic labels are ignored when scoring.
- The selected frames plus the transcript go to a Bedrock vision model. The default is Claude Haiku 4.5 (`global.anthropic.claude-haiku-4-5-20251001-v1:0`), overridable with `THUMBNAIL_MODEL`.
- Three different concepts are drawn by the app's own text renderer in the requested or source format. Preview, choose, download or regenerate them from `/shorts/:id/thumbnails`.
- The selected thumbnail is saved with the video and is returned by the downloads API.

## Authentication and sessions

```mermaid
sequenceDiagram
    participant U as Browser
    participant A as api Lambda
    participant D as DynamoDB

    U->>A: POST /auth/login or /auth/google/callback
    A->>D: Load user (bcrypt check or Google profile)
    A->>D: Store hashed refresh token, familyId, 7-day TTL
    A-->>U: Access JWT (15 min) + refresh token

    U->>A: Request with Authorization: Bearer <access>
    A-->>U: 200, or 401 when the access token expired

    U->>A: POST /auth/refresh
    A->>D: Validate current refresh token and rotate it
    alt rotated token is reused
        A->>D: Revoke the whole token family
        A-->>U: 401
    else normal refresh
        A-->>U: New access token + rotated refresh token
    end
```

- Google OAuth and email/password sign-in coexist.
- Passwords are hashed with bcrypt. Refresh tokens are random, stored hashed, and scoped to a session family.
- Access tokens live 15 minutes; refresh tokens live 7 days and slide forward on each use.
- Reuse of an already-rotated refresh token revokes the family (stolen-token detection). Rotated sessions are retained for a short window (5 minutes) so reuse can be detected.
- Session rows carry a DynamoDB TTL (`expiresAt`) so expired sessions clean themselves up.
- All project and shorts routes require a valid access token, except `GET /shorts/limits`. CORS is restricted to the production origin.

## Data model

DynamoDB is single-table per concern, with composite `PK`/`SK` keys:

| Table | Item | PK | SK | Notes |
|---|---|---|---|---|
| `indifferent-fun-users` | User profile | `USER#<userId>` | `PROFILE` | Email, display name, password hash, notification preferences, promotional email consent (`marketingConsent`, `marketingConsentAt`, `marketingConsentSource`, `marketingStatus`, `marketingUnsubscribedAt`; opt-in only, absent means no) |
| `indifferent-fun-users` | Email lookup | `EMAIL#<email>` | `PROFILE` | Unique email index used at signup/login |
| `indifferent-fun-sessions` | Refresh session | `SESSION#<tokenHash>` | `SESSION` | User ID, token family, `rotated` flag, `expiresAt` TTL |
| `indifferent-fun-projects` | Quiz project | `USER#<userId>` | `PROJECT#<projectId>` | Design, voice, status, S3 keys, branding, watermark, linked shorts job IDs |
| `indifferent-fun-projects` | Shorts job | `USER#<userId>` | `SHORTS#<jobId>` | Source metadata, status, progress, transcript key, ranked segments, clips, caption style, edits |
| `indifferent-fun-projects` | Thumbnail set | `USER#<userId>` | `THUMBS#<jobId>` | Generation, stage, progress, three suggestions, selection |
| `indifferent-fun-projects` | Story plan | `USER#<userId>` | `STORYPLAN#<planId>` | One item per planning attempt: status (`pending`, `ready`, `failed`), model, story length, detected script, error code, and the plan as JSON. The story text is never stored. `planId` is a UUIDv7, so the sort key orders by creation time |
| `indifferent-fun-projects` | Story video | `USER#<userId>` | `STORYVIDEO#<jobId>` | Status and progress, the plan's scenes with the copied media and narration keys, language, voice, caption style, output key, and on failure an error code and the stage that failed. `jobId` is a UUIDv7, so the sort key orders by creation time |
| `indifferent-fun-marketing` | Scheduled promotional email | `USER#<userId>` | `MSG#<campaign>#<step>` | One item per email to send: status (`pending`, `sending`, `sent`, `failed`, `skipped`, `cancelled`), send time, attempts, reason, SES message id. The key makes scheduling idempotent. Messages still to do carry `dueShard`/`dueAt` and sit in the sparse `due-index`. Time to live on `expiresAt`, about 400 days. Created by `deploy/setup-campaigns.sh` |
| `indifferent-fun-marketing` | Release announcement | `ANNOUNCEMENT` | `RELEASE#<GitHub release id>` | Version, release date, the content as JSON (title, summary, highlights; plain text), status (`draft`, `approved`, `sending`, `sent`, `skipped`), revision, who edited, approved and sent it, the scan cursor while sending, and delivery counts (`scheduled`, `sent`, `failed`, `skipped`). The key makes each release announceable once; its emails are messages of campaign `release`, step `r<id>` |
| `indifferent-fun-stock-cache` | Stock search result | cache key | none | A 24 hour cache of stock-library searches that every container shares, with an epoch item that flushes it. Time to live on `expiresAt`. Created by `deploy/setup-stock-cache.sh` |

S3 layout (`indifferent-fun-assets`):

| Prefix | Contents | Lifecycle |
|---|---|---|
| `uploads/<userId>/<projectId>/` | Quiz TXT files and logos | Moves to Glacier Flexible Retrieval after 30 days |
| `uploads/<userId>/<jobId>/` | Shorts source media | Moves to Glacier Flexible Retrieval after 30 days |
| `temp/<projectId>/` | Generated slides and audio | Deleted after 7 days |
| `output/<projectId>/` | Final quiz video and thumbnail | Stays in Standard |
| `shorts/<userId>/<jobId>/` | Transcripts, raw Transcribe output, clips, thumbnails | Clips stay in Standard for gallery playback |
| `storyvideo-work/<userId>/<jobId>/` | Copied stock files, narration audio and word timings | Deleted after 7 days |
| `storyvideo/<userId>/<jobId>/` | The finished story video | Kept until the user deletes it |

Incomplete multipart uploads are aborted after 1 day. Objects under 128 KB never transition to Glacier (S3 minimum billable size). The bucket has versioning, AES-256 server-side encryption and public access blocked. Downloads use presigned URLs.

## Features

- Google OAuth + email/password authentication (bcrypt, JWT access + 7-day sliding refresh with reuse detection)
- Unified projects: quiz configuration + linked shorts jobs + watermark preferences, persistent across logins
- Upload TXT quiz files with multiple-choice questions
- Multiple correct answers per question (e.g. "Select TWO")
- 5 Amazon Polly voices (Joanna, Matthew, Amy, Brian, Aditi)
- 6 slide designs (`classic`, `modern`, `education`, `dark`, `minimal`, `neon`), each with its own palette, type scale and layout
- Real-time pipeline progress, video preview and download
- AI Shorts: transcription, Bedrock engagement ranking, subject-tracked 9:16 rendering on Fargate Spot
- Caption presets (`bold`, `minimal`, `karaoke`, `clean`), editable clip boundaries and caption text
- AI thumbnails: frame scoring, Rekognition faces/objects, Bedrock vision, three design concepts, preview/select/download/regenerate
- Story to video: a model plans scenes from a written story, a stock photo or clip is chosen per scene from Pexels and Pixabay, Polly narrates in the story's own language, and a resumable Fargate task renders the 9:16 video
- Stock-media handling for Story videos: searches cached for 24 hours in a table every container shares, retries with backoff, throttle waits for the file host, and the provider credit shown wherever a picture is chosen
- Success metrics for Story videos on a CloudWatch dashboard (`indifferent-fun-story`)
- Shorts history dashboard and per-job clip gallery
- Channel branding: uploaded logo overlay and handle on renders
- Email notifications on completion or failure, with per-user preferences
- Promotional email, opt-in only (#370, in progress): an unchecked checkbox at sign-up records consent. A new account that ticks it gets the welcome sequence (`backend/internal/campaign/welcome`): five emails at once and after 1, 3, 7 and 14 days, about getting started, the other tools, creator tips and what is new. The sequence starts at sign-up for Google and when the address is confirmed for email and password. Each email has a responsive HTML part (one 600px column of tables, inline styles, no images or tracking) and a plain-text part. `backend/internal/campaign` schedules each email as one DynamoDB item and a worker sends what is due. Each message is claimed with a conditional write, so it goes at most once. Consent, a confirmed address and the SES suppression list are checked again at send time. A throttle is retried with backoff (2, 4, 8, 16 minutes, five attempts), a permanent rejection is not retried, and an unknown outcome is never resent. Nothing goes without a signed unsubscribe link in both the text and the HTML part and a one-click `List-Unsubscribe` header. The link works without signing in and lasts as long as the signing key (`UNSUBSCRIBE_SIGNING_KEY`, an SSM SecureString shared by the worker and the API). Unsubscribing, from the link, a mail client's button or Settings, sets the profile to unsubscribed first and then cancels what was scheduled, so a message claimed at that moment still sees the profile and is skipped. Job notifications are not affected. Counts go to CloudWatch (`Indifferent/Campaigns`: Scheduled, Sent, Failed, Skipped, Retried, Unsubscribed by source, Cancelled), and bounces and complaints come from the `indifferent-marketing` configuration set by campaign. A complaint also unsubscribes the account (the `marketingfeedback` Lambda, through an SNS topic only that configuration set may publish to) and cancels what was scheduled for it; the `user` tag on each email names the account, and the email index is the fallback. Release announcements (`backend/internal/release`): a signed GitHub webhook turns each published release into a draft. The draft keeps only the release name, its first paragraph and the bullets under "Highlights", reduced to plain text without links, issue or ticket numbers or mentions, because the repository is private and its notes are written for the team. An admin edits it at `/admin/announcements`, previews the email, approves the revision they read and sends it. Once approved it also appears on What's New (`/whats-new`, one page per release at `/whats-new/<version>`), for everyone, emailed or not. Release emails link there; a skipped release appears nowhere. The worker then reads the users table a page at a time, saves its place, and schedules one email per person whose consent allows it. The message key is per person and release, so nobody gets it twice. Logs carry campaign, step and user id, never an address or a body. Sending is off until it is switched on
- Glacier-aware downloads: archived videos return `202` and trigger a restore instead of a broken link
- Failure classification for shorts jobs (`failedStage`, `errorCode`) so the UI can offer a safe retry
- Light/dark theme toggle and PWA support
- Prerendered public pages, sitemap and structured data for SEO

## Supported TXT formats

### Numbered (with correct answers marked by `*`)

```text
1. What is the capital of France?
A) London
B) Paris *
C) Berlin
D) Madrid

2. Select TWO correct answers.
A) Wrong
B) Correct one *
C) Wrong
D) Wrong
E) Correct two *
```

### Bulleted

```text
What is the largest planet?
- Jupiter *
- Saturn
- Earth
```

### Tabbed

```text
What is 2+2?
	A) 3
	B) 4 *
	C) 5
```

Mark correct answers with a `*` suffix. Multiple `*` markers are supported for multi-select questions. Parsing warnings are stored on the project so skipped or malformed lines are visible instead of silently dropped.

## Feedback form

A floating **Feedback** button on every page opens a form (Bug Report, Feature Suggestion, New Tool Request, Other; up to 4,000 characters; an optional reply email). `POST /feedback` validates the request again on the server, limits each source address (3 in 10 minutes per Lambda instance, 10 a day in DynamoDB, keyed by a hash of the address), drops honeypot hits silently, and emails the message through SES to `FEEDBACK_TO` (default `support@indifferent.fun`) with the sender's address as Reply-To. Nothing is stored, and the text and addresses are never logged. It is off until `FEEDBACK_ENABLED=true` is set on the API Lambda; it sends from the same address as the confirmation emails, so the API role needs the policy from `deploy/setup-email-verification.sh`.

## Limits and output specifications

**AI Shorts source limits** (enforced by the API and exposed through `GET /shorts/limits`):

- Maximum duration: 1 hour (3600 seconds)
- Maximum upload size: 2 GB (Amazon Transcribe's direct-from-S3 limit)
- Accepted types: `mp4`, `mov`, `mp3`, `wav`
- Clips per job: 3
- Clip duration: 30–90 seconds

**Quiz video output:**

- Resolution: 1920×1080
- Codec: H.264, 30 fps
- Audio: AAC, 128 kbps
- Structure per question: question slide + narration → answer-reveal slide + answer narration
- Multiple correct answers are highlighted in green with a checkmark

**Shorts output:**

- Resolution: 1080×1920 (9:16), 30 fps
- Video: H.264 (`veryfast`), source audio retained (AAC for audio-only sources)
- Captions: burned in, word-level timing from Transcribe
- Crop: face-tracked when a face is found, otherwise blur-fill

**Story to video limits** (enforced by the API and exposed through `GET /story-plans/limits` and `GET /story-videos/limits`):
- Story: 30 to 5,000 characters. A longer story is summarised, because 90 seconds of speech holds about 225 words
- Plan: 2 to 10 scenes, 2 to 15 seconds each. The whole video is 10 to 90 seconds, and the planner aims for 30 to 60
- Voices: Joanna, Matthew, Amy, Brian and Aditi for English; Aditi for Hindi. Narration is never translated
- Per account: 20 plans an hour, 2 videos being made at once and 10 started in 24 hours (cancelled and failed ones count). A plan that failed because the planner timed out or was unavailable does not count towards the 20, but every attempt counts towards a cap of 40 an hour

**Story video output:**
- Resolution: 1080×1920 (9:16), 30 fps
- Video: H.264, audio: AAC
- Captions: burned in, timed to the Polly word timings, or spread evenly when the timings cannot be used
- The download is the finished video only, never the stock files on their own

## Tech stack

| Layer | Technology | Purpose |
|---|---|---|
| Frontend | Angular 20.3 + TypeScript 5.9 | SPA |
| Styling | Tailwind CSS 4.3 + Angular Material/CDK | Layout and components |
| Animations | GSAP 3.15, Motion One, Three.js 0.186, page-flip | Landing-page hero and micro-interactions |
| Icons | Lucide | Consistent SVG icon set |
| PWA | Angular service worker + web manifest | Installable app and asset caching |
| Backend | Go 1.26 | Lambda functions, API and workers |
| Auth | Google OAuth + email/password + JWT | Authentication and sessions |
| Database | DynamoDB (on-demand) | Users, sessions, projects, shorts jobs, thumbnails, story plans and videos, stock cache |
| Storage | S3 + Glacier lifecycle | Uploads, slides, audio, clips, videos |
| Narration | Amazon Polly (Standard) | 5 voices; Aditi also narrates Hindi in Story videos |
| Transcription | Amazon Transcribe | Word-level timestamps for Shorts |
| Ranking | Amazon Bedrock (Moonshot Kimi K3 by default) | Engagement scoring; Nova Pro and Claude fallbacks |
| Story planning | Amazon Bedrock (Qwen3 235B by default, DeepSeek V3.2 as fallback, both served in ap-south-1; Kimi, Nova and Claude selectable with `PLANNING_MODEL`) | Splits a story into scenes with narration and search keywords |
| Stock media | Pexels and Pixabay APIs | Photos and clips for Story videos; results cached for 24 hours |
| Faces/objects | Amazon Rekognition (`DetectFaces`, `DetectLabels`) | Reframing and thumbnail scoring |
| Thumbnails | Rekognition + Bedrock vision (Claude Haiku 4.5 by default) | Three AI thumbnail concepts |
| Video | FFmpeg (static binary / container image) | MP4 composition, reframing, captions, thumbnails |
| Slides | Go native image rendering | 1920×1080 PNG generation |
| Orchestration | AWS Step Functions | Quiz, shorts, thumbnail and story state machines |
| Containers | Amazon ECS Fargate + Fargate Spot | Render and thumbnail tasks |
| Frontend hosting | AWS Amplify Hosting | SPA delivery and custom domain |
| API | Amazon API Gateway | REST API with custom domain |
| DNS / TLS | Route 53 + ACM | Domain and HTTPS |
| Email | Amazon SES | Completion and failure notifications |
| CI / security | GitHub Actions + CodeQL | Static analysis for Go and TypeScript |

## Project structure

```text
.
├── backend/                        # Go 1.26 Lambda functions and workers
│   ├── cmd/
│   │   ├── api/                    # REST API entrypoint
│   │   ├── parser/                 # TXT parsing worker
│   │   ├── slidegen/               # PNG slide generation worker
│   │   ├── narrator/               # Polly narration worker
│   │   ├── renderer/               # FFmpeg renderer (container image)
│   │   ├── statusupdater/          # DynamoDB status transitions
│   │   ├── notifier/               # SES completion/failure emails
│   │   ├── shortstranscribe/       # Transcribe start/poll worker
│   │   ├── shortsrank/             # Bedrock engagement ranking worker
│   │   ├── shortsrender/           # Fargate 9:16 render task
│   │   ├── storyrender/            # Fargate story-video render task
│   │   ├── storypipeline/          # Prints the story state machine
│   │   ├── storydashboard/         # Prints the story metrics dashboard
│   │   ├── thumbnails/             # Fargate AI thumbnail task
│   │   └── templatepreview/        # Slide-template preview generator
│   ├── internal/
│   │   ├── api/                    # Router, handlers, validation
│   │   ├── auth/                   # Google OAuth, passwords, JWT, sessions
│   │   ├── config/                 # Environment configuration
│   │   ├── models/                 # Shared data structs
│   │   ├── narrator/               # Polly service + handler
│   │   ├── notifier/               # Email rendering and delivery
│   │   ├── notifyprefs/            # Per-user notification preferences
│   │   ├── parser/                 # Format detection and extraction
│   │   ├── pipeline/               # Quiz state machine + status client
│   │   ├── renderer/               # FFmpeg compositor + handler
│   │   ├── shorts/                 # Transcribe, rank, render, pipeline JSON
│   │   ├── slidegen/               # Native slide renderer + themes
│   │   ├── stockcache/             # Stock-search cache shared by every container
│   │   ├── stockmedia/             # Pexels and Pixabay search, retries, licence notes
│   │   ├── storage/                # S3 client, presigning, Glacier restore
│   │   ├── storyjob/               # Story video job: copy, narrate, render, runner
│   │   ├── storymetrics/           # CloudWatch metrics for Story videos
│   │   ├── storyplan/              # Story to plan (Bedrock) and plan editing
│   │   ├── storyvideo/             # Timeline, captions and the FFmpeg command
│   │   └── thumbnail/              # Extract, score, analyze, plan, render
│   └── templates/classic/          # Legacy HTML slide templates
├── frontend/                       # Angular 20 SPA
│   ├── src/app/
│   │   ├── auth/                   # OAuth callback, login, guards
│   │   ├── core/                   # Services, interceptors, API client
│   │   ├── pages/                  # Landing, dashboard, projects, shorts, story, tools, blog…
│   │   ├── projects/               # Project domain components
│   │   ├── shared/                 # Shared models and helpers
│   │   └── types/                  # TypeScript domain types
│   ├── public/                     # Manifest, icons, sitemap, robots.txt, OG image
│   ├── src/environments/           # API URL, Google client ID, redirect URI
│   └── scripts/prerender.mjs       # Post-build static prerender for SEO
├── deploy/                         # One-time and targeted AWS setup scripts
├── scripts/                        # Template preview generation
├── anti-slop/                      # Design/slop audit notes
├── DESIGN.md                       # Brand, palette, type and motion direction
├── amplify.yml                     # Amplify build configuration
└── .github/workflows/codeql.yml    # CodeQL analysis (Go + TypeScript)
```

## Getting started

### Prerequisites

- Go 1.26+
- Node.js 22+ (Angular 20 also accepts Node 20.19+ or 24+)
- Docker (for the renderer and worker container images)
- AWS CLI configured (only needed for deployment)
- FFmpeg (only needed if you run renderer code locally outside Docker)

### Local development

```bash
# Frontend
cd frontend
npm install
npm start                 # http://localhost:4200

# Backend
cd backend
go mod download
go build ./...
go test ./...
```

The frontend expects the API base URL from its environment configuration. The deployed API lives on the custom domain behind API Gateway; adjust the environment file for local pointing.

### Regenerating design previews

```bash
bash scripts/generate-template-previews.sh
```

The generated WebPs are committed because the frontend build has no Go toolchain. `go test ./cmd/templatepreview` fails when a committed preview no longer matches the renderer, and the failure points back to this script.

## Configuration

Secrets are never checked in. Start from [`deploy/.env.example`](deploy/.env.example):

```bash
cp deploy/.env.example deploy/.env
# fill in GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET, JWT_SECRET
source deploy/.env
```

Generate the JWT secret with `openssl rand -hex 32`.

**Common Lambda environment variables**

| Variable | Used by | Purpose |
|---|---|---|
| `S3_BUCKET` | API, workers | Assets bucket (`indifferent-fun-assets`) |
| `DYNAMODB_TABLE` | API, workers | Projects/shorts table |
| `USERS_TABLE` | API, notifier | User profiles |
| `SESSION_TABLE` | API | Refresh sessions |
| `JWT_SECRET` | API | JWT signing key |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | API | Google OAuth credentials |
| `GOOGLE_REDIRECT_URI` | API | OAuth callback URL |
| `STATE_MACHINE_ARN` | API | Quiz state machine |
| `SHORTS_STATE_MACHINE_ARN` | API | Shorts state machine |
| `THUMBNAIL_STATE_MACHINE_ARN` | API | Thumbnails state machine |
| `RANKING_MODEL` | `shorts-rank` | `kimi` (default), `nova`, or `claude` |
| `THUMBNAIL_MODEL` | `thumbnails` | Bedrock vision model ID |
| `PEXELS_API_KEY` / `PIXABAY_API_KEY` | Story2Shorts stock search (`backend/internal/stockmedia`) | Provider API keys. Either one alone is enough; a missing key leaves that provider out. Pexels has paused new key issuance, so Pixabay alone is the working setup for new accounts. Backend only, never sent to the browser. The API reads them for `/stock-media/search`, and the `storyrender` task for its downloads; `deploy/setup-storyvideo.sh` puts them in SSM for the task and adds any the API lacks (a key the API already has is left as it is). |
| `STOCK_CACHE_TABLE` | API, `storyrender` | Name of the DynamoDB table (`indifferent-fun-stock-cache`) that holds the stock-media cache shared by every container (`backend/internal/stockcache`). Unset, each container keeps its own in-memory cache, which is the default. Created and set on the API by `deploy/setup-stock-cache.sh`. `deploy/setup-storyvideo.sh` gives it to the worker's task definition too, with `dynamodb:GetItem` and `PutItem` on that one table, when the table exists when it runs; run the cache script first, or run the story-video script again after it. |
| `STORY_AUTOPICK_ENABLED` | API | `true` or `1` gives each scene of a new plan a Pixabay picture (#302); the user can swap or remove it. Off by default. Leave it off until Pixabay has confirmed its API terms allow these searches: the docs ask for "real human requests" and no "lots of automated queries". Scenes whose keywords look like contact details or long numbers are never searched. Unset or anything else, scenes start empty as before. |
| `STORY_FORMATS_ENABLED` | API | `true` or `1` lets a plan be made as a post read aloud (`reddit`), a two-voice `dialogue` or a `chat` story (#332). The user's text is narrated as written; one call to the planning model checks it against the content rules and suggests a background. Needs `STORY_PLAN_ENABLED`. Off by default. A post is rendered with a neutral title card, a dialogue with each speaker's name over the captions, and a chat as message bubbles with a typing bubble and sound cues synthesised in code (no audio files). With it on, `/story` offers the three formats next to a story, with a sketch of the first frame, a background picker and a voice for each speaker. |
| `STORYVIDEO_STATE_MACHINE_ARN` | API | The story-video state machine (`indifferent-fun-story-pipeline`). Set by `deploy/setup-storyvideo.sh`. Unset, `POST /story-videos` answers `503` while the other story-video routes keep working. `bash deploy/setup-storyvideo.sh --unwire-api --apply` removes it, which is the kill switch for making videos. |
| `S3_BUCKET` / `DYNAMODB_TABLE` / `USER_ID` / `JOB_ID` | `storyrender` (Fargate task) | The bucket and projects table are in the task definition; Step Functions passes the user and job ids per run. Stock keys reach the task as SSM SecureString parameters under `/indifferent-fun/story-render/`, never as plain environment values. |
| `STORY_PLAN_ENABLED` | API | Switch for the Story2Shorts planner (`/story-plans`). `true` or `1` turns it on; unset or anything else leaves it off, so the routes answer `503` and nothing calls Bedrock. It is the kill switch. |
| `PLANNING_MODEL` | API | Model for the planner: `qwen` (default, Qwen3 235B A22B 2507), `deepseek`, `kimi`, `nova` or `claude`. An unknown value means the default. Needs `bedrock:InvokeModel`, which the shared Lambda role already has. |
| `PLANNING_FALLBACK_MODEL` | API | Model asked when the first times out, fails or answers with an unusable plan: `deepseek` (default, DeepSeek V3.2), any `PLANNING_MODEL` value, or `none` for no fallback. The first model gets 15 of the 25 seconds and the fallback the rest, so a plan still answers within the API's limit. The plan record's `model` is the one that made the plan. |
| `SES_CONFIG_SET` / `FROM_ADDRESS` / `REPLY_TO` / `APP_BASE_URL` | `notifier` | Email delivery settings |
| `ADMIN_ALERT_EMAIL` | API | Where to send one email per new account (Google or email sign-up), numbered by the `COUNTER#accounts` item in the users table. Unset sends nothing. `@example.com` test accounts are neither counted nor reported. Best effort: it gives up after 3 seconds and never fails a sign-in. Seed the counter once with `scripts/ops/user_counts.py --seed-counter --apply`. |

The deploy scripts default to region `ap-south-1` and the `indifferent-fun` project prefix. Override the values in the scripts if you deploy elsewhere.

## Deployment

The `deploy/` directory contains scripts rather than Terraform. They are intended to be run manually, in order, against a real AWS account.

```bash
source deploy/.env

# 1. Base stack: DynamoDB, S3, IAM, Lambdas, quiz state machine
bash deploy/setup.sh

# 2. API Gateway routing and custom domain
bash deploy/setup-apigateway.sh
bash deploy/setup-custom-domain.sh

# 3. AI Shorts stack
bash deploy/setup-shorts.sh

# 4. AI thumbnails stack
bash deploy/setup-thumbnails.sh

# 5. Optional: email notifications (SES identity, config set, alarms)
bash deploy/setup-ses-identity.sh
bash deploy/setup-notifications.sh
# 6. Optional: a stock-media cache shared by every container (table, TTL, one API variable)
bash deploy/setup-stock-cache.sh            # dry run
bash deploy/setup-stock-cache.sh --apply
# 7. Optional: the Story2Shorts success-metrics dashboard, and the indifferent-fun-story-plans-failing alarm
#    (4+ failed plans in 15 minutes, at least as many failed as succeeded; e-mails the alerts topic)
bash deploy/setup-story-metrics.sh            # dry run
bash deploy/setup-story-metrics.sh --apply
# 8. Optional: Story2Shorts videos (needs steps 3 and 5; run step 6 first to share the stock cache with the worker)
bash deploy/setup-notifications.sh --apply    # the deployed notifier must know the "story" kind
bash deploy/setup-storyvideo.sh               # dry run: read-only, prints the plan
bash deploy/setup-storyvideo.sh --apply       # stock-key parameters, roles, 7-day expiry of working files, image, task definition, state machine, API variable
# 9. Optional: promotional email (#370; needs step 5). Table, marketing SES config set, alarms, worker, 5-minute schedule.
#    Sending stays off until asked: --mode allowlist --test-recipients a@x.com, or --mode live --confirm-live.
bash deploy/setup-campaigns.sh                # dry run
bash deploy/setup-campaigns.sh --apply
```
`setup-storyvideo.sh` reads `PIXABAY_API_KEY` and/or `PEXELS_API_KEY` from `deploy/.env`, stores them in SSM, and refuses to go on without one. Working files under `storyvideo-work/` expire after 7 days only once this script has been applied; the Privacy page says so. It builds a Docker image, so it needs Docker, and it does not deploy the API code (it prints the commands). The scripts in steps 6 to 9 are dry runs unless given `--apply`.

Frontend deployment is handled by Amplify from [`amplify.yml`](amplify.yml): `npm ci`, production Angular build, `node scripts/prerender.mjs`, then `node scripts/check-fonts.mjs`, which fails the build if a self-hosted font is not on the checked list, lacks its licence file or is missing its files. To reproduce the production build locally:

```bash
cd frontend
npm ci
npx ng build --configuration production
node scripts/prerender.mjs
node scripts/check-fonts.mjs
```

Lambda code is updated by re-running the relevant setup script (`setup.sh`, `setup-shorts.sh`, or `setup-thumbnails.sh`); each updates existing functions instead of failing on duplicates.

There are also focused patch scripts for existing environments (`setup-support-mail.sh`, `set-shorts-render-size.sh`, and the `patch-*.sh` scripts).

## API endpoints

All `/projects`, `/settings` and `/shorts` routes require `Authorization: Bearer <access token>`, except `GET /shorts/limits`.

### Auth

| Method | Path | Description |
|---|---|---|
| POST | `/auth/google/callback` | Exchange a Google OAuth code for tokens |
| POST | `/auth/signup` | Register with email + password. Optional `marketingConsent` (boolean, default false) |
| POST | `/auth/login` | Sign in with email + password |
| POST | `/auth/refresh` | Rotate the refresh token and issue a new access token |
| POST | `/auth/logout` | Invalidate the current session |
| GET | `/auth/me` | Current user profile |

### Settings

| Method | Path | Description |
|---|---|---|
| GET | `/settings/notifications` | Read notification preferences |
| PUT | `/settings/notifications` | Update notification preferences |
| GET | `/settings/marketing` | Whether promotional email is on (`subscribed`) and whether the address is confirmed |
| PUT | `/settings/marketing` | `{"subscribed": true\|false}`. On records consent from Settings; off unsubscribes and cancels scheduled promotional email |

### Unsubscribe (no sign-in)

| Method | Path | Description |
|---|---|---|
| POST | `/unsubscribe` | Withdraws promotional email consent for the account a signed token names, and cancels what was scheduled. One-click from a mail client (RFC 8058): token in `?t=`, body `List-Unsubscribe=One-Click`. From the `/unsubscribe` page: JSON `{"token": "..."}`. `400` for a token that is not ours, `503` until `UNSUBSCRIBE_SIGNING_KEY` is set |
| GET | `/unsubscribe` | Redirects to the `/unsubscribe` page, which asks first. A GET never unsubscribes, because mail scanners open links by themselves |

### Release announcements

| Method | Path | Description |
|---|---|---|
| GET | `/whats-new` | No sign-in. The announcements an admin approved (approved, sending or sent), newest first: `version`, `title`, `summary`, `publishedAt`, `highlights`. Nothing else: no release id, no GitHub link, no names. Each Lambda container caches it for a minute (`Cache-Control: public, max-age=60`) |
| POST | `/webhooks/github` | GitHub's release webhook, no sign-in. A delivery must carry a valid `X-Hub-Signature-256` for `GITHUB_WEBHOOK_SECRET`, otherwise `401`. A published, non-draft, non-prerelease release of `GITHUB_REPOSITORY` becomes a draft announcement, once per release id (`201`, then `200` on redelivery). Anything else is acknowledged with `202` and ignored. `503` until it is configured |
| GET | `/admin/announcements` | All announcements, newest first, with delivery counts. Admins only (`ADMIN_USER_IDS`), `403` for anyone else |
| GET | `/admin/announcements/{id}` | One announcement |
| PUT | `/admin/announcements/{id}` | `{revision, title, summary, highlights}`. Cleaned to plain text (no links, issue numbers or mentions). An approved one goes back to draft. `409` if it changed since `revision` |
| GET | `/admin/announcements/{id}/preview` | The email as it will be sent: `{subject, html, text}` |
| POST | `/admin/announcements/{id}/approve` | `{revision}`: approves that revision of a draft |
| POST | `/admin/announcements/{id}/send` | `{revision}`: sends an approved announcement. The worker then schedules one email per opted-in person, in live mode only |
| POST | `/admin/announcements/{id}/skip` | Never email this release |

### Projects (quiz films)

| Method | Path | Description |
|---|---|---|
| GET | `/projects` | List the user's projects |
| POST | `/projects` | Create a project (design, design options, voice, optional watermark and linked shorts job) |
| GET | `/projects/:id` | Get a project |
| PUT | `/projects/:id` | Update name, design, voice, branding or watermark |
| DELETE | `/projects/:id` | Delete a project and its assets |
| POST | `/projects/:id/upload` | Get a presigned URL for the TXT file |
| POST | `/projects/:id/logo` | Get a presigned URL for a PNG logo |
| GET | `/projects/:id/logo` | Get a presigned logo URL |
| POST | `/projects/:id/slide-preview` | Render the project's first question as a PNG (10/min; body may override design, options or question) |
| POST | `/projects/:id/start` | Start the quiz pipeline |
| GET | `/projects/:id/status` | Pipeline status and progress |
| GET | `/projects/:id/download` | Signed video/thumbnail URL; `202` while a Glacier restore is pending |

### Shorts

| Method | Path | Description |
|---|---|---|
| GET | `/shorts` | List jobs, newest first |
| POST | `/shorts` | Create a job (optional `projectId` link) |
| POST | `/shorts/:id/upload/multipart/initiate` | Open a multipart upload for a source over 16 MB (`{size}`) |
| POST | `/shorts/:id/upload/multipart/parts` | Presigned URLs for a batch of parts (`{uploadId, partNumbers, accelerate?}`), valid for 1 hour. The reply says `accelerated` |
| POST | `/shorts/:id/upload/multipart/complete` | Assemble the parts (`{uploadId, parts: [{partNumber, etag}]}`) and verify the source |
| GET | `/shorts/:id/upload/multipart?uploadId=` | Parts S3 holds for an open upload, used to resume |
| DELETE | `/shorts/:id/upload/multipart?uploadId=` | Abort an upload and discard its parts |
| GET | `/shorts/limits` | Source duration/size/type limits |
| GET | `/shorts/:id` | Job status and progress |
| POST | `/shorts/:id/start` | Start the shorts pipeline |
| POST | `/shorts/:id/cancel` | Cancel a running job |
| POST | `/shorts/:id/retry` | Retry a failed job |
| DELETE | `/shorts/:id` | Delete a job and its assets |
| PUT | `/shorts/:id/style` | Update the job's caption style |
| GET | `/shorts/:id/clips` | List rendered clips |
| GET | `/shorts/:id/clips/:clipId/captions` | Transcript words inside the clip window, for editing |
| PUT | `/shorts/:id/clips/:clipId` | Update clip boundaries or caption text |
| GET | `/shorts/:id/clips/:clipId/url` | Presigned clip URL; `202` while restoring |

Sources up to 16 MB upload with one presigned PUT, the URL returned by `POST /shorts`. Larger sources use the multipart routes: 16 MB parts, five at a time, each retried on its own. Finished parts are saved in the browser, so a reload or a dropped connection continues from the last finished part when the same file is chosen again.

Part uploads can go through S3 Transfer Acceleration (`<bucket>.s3-accelerate.amazonaws.com`) for users far from ap-south-1. It is controlled by the `S3_ACCELERATE` environment variable on the API Lambda: `true` or `1` turns it on, unset or anything else leaves it off (the default, and the kill switch). The bucket must have acceleration enabled first. Cost: uploads through acceleration are charged $0.04/GB via US, EU and Japan edge locations and $0.08/GB via other edge locations, and are not charged when AWS judges the transfer not faster. The regional endpoint is free for inbound data. Single PUTs (16 MB and under) and all server-side S3 calls stay on the regional endpoint. If a network blocks the accelerate host, the browser asks for regular URLs (`accelerate: false`) for the rest of that upload.

### Story plans

Story2Shorts phase 2 (issue #191). A story goes in; a plan comes out: a hook, then 2 to 10 scenes of at most 90 seconds in total, each with narration, a duration, an English visual description, English stock-search keywords and a preferred media type (`photo` or `video`). Turned on by `STORY_PLAN_ENABLED`; off, the routes below answer `503`.

| Method | Path | Description |
|---|---|---|
| GET | `/story-plans/limits` | What the planner accepts (story length, scene and length limits, plans per hour). No sign-in needed. `enabled` says whether the planner is on |
| POST | `/story-plans` | Plan a video from `{story}`. Answers `201` with the plan. The call is synchronous: typically 5 to 10 seconds, the slowest of 34 measured calls took 14 seconds, and it is cut off at 25 |
| GET | `/story-plans/:id` | Read a stored plan back, with `revision` and, for scenes that have a pick, the asset to show (`media[]`) and the provider credits (`mediaAttributions[]`). Another user's plan is `404` |
| PUT | `/story-plans/:id` | Save edits: `{revision, scenes: [{narration?, media?: {provider, type, id}, clearMedia?}]}`, exactly one entry per scene, in order. All or nothing |
| GET | `/stock-media/search` | Find photos or clips for a scene: `q`, `type` (`photo` or `video`), optional `provider`, `orientation`, `page`, `perPage` (30 at most; a larger value is lowered, not refused). Answers `assets[]`, `attributions[]`, and `failures[]` when one provider did not answer |
| GET | `/stock-media/assets` | Look up chosen assets: `refs=pexels:photo:123,pixabay:video:456` (10 at most). Each item has an `asset`, or `status` `unavailable` (gone, do not retry) or `error` (temporary) |

- **Editing and conflicts.** Every plan has a `revision`, starting at 1 and rising by one on each saved edit. `PUT` must send the revision it was based on. If the plan has changed since (another tab, another device), the answer is `409` `STALE_REVISION` and nothing is written; reload and edit again. The check is made in the database write itself, so two saves that race cannot both win. Edited narration must be mostly in the story's own writing system (a Hindi story cannot be edited into English narration), and the total must stay within 90 seconds: an edit that would go over is refused, never trimmed. A plan that is not `ready` answers `409` `NOT_READY`.
- **What is stored.** A plan stores only `{provider, type, id}` for each pick, never a provider URL: Pixabay forbids keeping hotlinks and Pexels video links are signed. Asset details are looked up again on every read. A new pick is checked with the provider before it is saved; picks that did not change are not checked, so narration can be edited while a provider is down.
- **What the browser gets.** A preview image, a light preview clip for videos, the provider page, the author and the credit text. The full-resolution file link is never sent to the browser. The page talks only to this API; no provider key or provider call is in the frontend.
- **Search allowance.** 120 searches an hour per user, counted in memory per Lambda container, so it stops a runaway client but is not an exact quota. Search is also bound by the providers' own limits (Pexels allows 200 requests an hour for the whole service); when one is hit the answer is `429` `PROVIDER_RATE_LIMITED`, or a `rate_limited` entry in `failures[]` if the other provider still answered.
- **Retries.** A provider call that fails with a 5xx or no answer is tried again, up to 3 tries in all, 250 ms then 500 ms apart (varied by a quarter), and never past a 6 second budget for the call. The budget is shorter than a request's own 10 second timeout on purpose: a provider that fails fast is tried again, one that hangs for the whole timeout is not, so retries never make a call slower than it already could be. A `429` is retried only when the provider said how long to wait and that is 2 seconds or less; the wait is honoured in full. Pexels sends no wait on a `429`, so it is never retried; a long wait is not sat out. The video worker retries harder (4 tries, waits up to 8 s, a 30 s rate-limit wait, a 90 s budget) for both the lookup and the file download, because a failure there would otherwise restart the whole task. Bad requests, bad keys and missing assets are never retried. Each retry, recovery and give-up is logged (`stockmedia_retry`, `stockmedia_recovered`, `stockmedia_gave_up`), and a search log line carries the provider's reported `quota_remaining`.
- **Shared cache.** Pixabay requires requests to be cached for 24 hours. By default each Lambda container keeps its own cache, so ten containers can each ask Pixabay the same question on the same day. With `STOCK_CACHE_TABLE` set to a table name, the API (and the video worker, once its task is given the variable) also keeps results in that DynamoDB table (`backend/internal/stockcache`), so the first container to ask answers for all. Unset, nothing changes; unset again, it goes back. Entries live 24 hours (Pixabay) or 1 hour (Pexels) and the expiry is checked on every read, so DynamoDB's slow TTL deletion only keeps the table small. A table that is slow or failing never slows or fails a search: calls time out after 0.5 s, three failures in a row leave the table alone for 30 s, and searches carry on from memory. The assets a search lists stay in the container that searched; only searches and lookups are shared. Log lines: `stockcache_enabled`, `stockcache_shared_hit`, `stockcache_*_failed`, `stockcache_table_resting`.
- **Flushing the cache.** `bash deploy/flush-stockmedia-cache.sh --apply` makes every container stop using what was cached, within about a minute, by changing one "epoch" item that every entry's key includes. Use it when Pixabay approves the API key for full access (photos then come as 1920 px, but cached searches keep the 1280 px ones for up to a day). The script prints the old epoch so it can be put back.
- **Auto-pick (#302, off by default).** With `STORY_AUTOPICK_ENABLED` on, making a plan also runs the picker's opening search (Pixabay, page 1, 12 a page, portrait) for each scene and keeps the first result no earlier scene uses; for a video scene, a clip at least as long as the scene comes first. It runs only inside a person's own "Plan my video" request, never in the background. At most 3 searches run at once per plan, and auto-pick adds at most 4 seconds, less when the plan took long enough that 4 more would pass 26 seconds from the start of the request. It never fails a plan: a scene with nothing found, no time left, or a provider error stays empty. A scene whose search words look like personal data (an email or `@` handle, a link, a phone-like number, or a run of 6 or more digits in any script) is not searched at all, so nothing about it reaches Pixabay unless the person opens the picker. Its searches yield to people: they go to Pixabay only while its last reported quota is 30 or more (cached answers are still used), they are not retried, and the provider's cooldown after a `429` applies. Searches a person makes in the picker have no such reserve. A picture it chose is marked `mediaSource: "auto"` on the scene until the user swaps or removes it. The plan record keeps the counts (`autoPick`: picked, empty, reasons, ms), and the log line `storyplan_autopick` has counts and reason codes only, no search words. Metrics: `PicturesAutoPicked`, `AutoPickScenesEmpty` by `Code` (`no_results`, `quota`, `error`, `budget`, `skipped_sensitive`), `AutoPicksReplaced`, `AutoPicksRemoved`. Swapping an auto-picked picture counts as `PicturesChosen` too; `PicturesReplaced` and `PicturesRemoved` stay about pictures the user chose.
- **Success metrics (issue #194).** The API and the notifier write CloudWatch embedded-metric lines to their logs (`backend/internal/storymetrics`), and CloudWatch turns them into metrics in the namespace `Indifferent/Story`. In the API each metric is one log write. The notifier makes one extra read and one extra write per ended story video (the job record, and the once-only claim below), and no setting or permission is needed, since it already reads and updates job records. Nothing identifies a user or a story: only counts, a generation time, and a failure code from a fixed list. `bash deploy/setup-story-metrics.sh` creates the dashboard `indifferent-fun-story`. What the five mean in the product as it is:
  - **Story to video**: finished videos ÷ stories submitted (plans made + plans that failed). The API counts plans; the notifier counts videos, because every way a video can end passes through it, including the ones the worker never reported (a crash, a stopped Spot task, retries running out).
  - **Generation time**: from "Make the video" to the finished file, so it includes waiting for a task to start. Average, slowest 10% and slowest.
  - **Stock coverage**: searches that found something ÷ searches. The product does not pick a picture for a scene: the picker searches the scene's keywords and the user chooses. So this counts searches (the first page, and only when every provider answered), not scenes, and a refinement the user types counts as well.
  - **Render failure rate**: failed ÷ (finished + failed). A video the user cancels is not a failure, and a video whose pipeline could not be started is counted by the API when it happens. The breakdown is by failure code, and a code outside the known list is shown as `OTHER`.
  - **Replacement rate**: pictures swapped or removed ÷ pictures chosen. Again nothing is suggested, so this is how often a chosen picture later changes. `NarrationsEdited` counts text edits, for the parent issue's "user edits".
  - **Video starts refused** (#301): every `POST /story-videos` writes one log line, `story_video_start user=<id> plan=<id> outcome=started|refused|error code=<API code>`, with internal ids only. A request that made no job is also counted as `VideoStartsRefused` by `Code`, from a fixed list (anything else is `OTHER`). A start whose pipeline would not run is not in it: it made a job, so it is `VideosStarted` and `VideosFailed` (`START_FAILED`). This tells "never clicked" (no line) from "clicked and refused".
  Rates are per day, so a quiet day is noisy. CloudWatch may, rarely, record a value twice, so the rates are a guide, not an audit. The notifier counts an execution once, with a `metricsExecution` attribute on the job record, so its own retries do not double a count. About a dozen metrics plus one per failure code that occurs: check CloudWatch's current per-metric price.
- **Licensing and attribution (issue #194).** What Pexels and Pixabay ask for, what the product does about each point, what could not be verified, and what is left for the owner to decide are in [`backend/internal/stockmedia/LAUNCH_CHECKLIST.md`](backend/internal/stockmedia/LAUNCH_CHECKLIST.md) (the rules themselves are in [`TERMS.md`](backend/internal/stockmedia/TERMS.md)). In the product: the picker credits the libraries above its results and asks people to check a picture for logos, recognisable people and private homes; the Terms (section 05) and Privacy pages cover Story videos; the finished-video panel says the download is the video only. It is an engineering summary, not legal advice, and the terms must be re-read before a commercial launch.
- **Story videos (issue #193).** A confirmed plan becomes a finished MP4: the chosen pictures are copied, each scene is narrated with Polly, and a Fargate task (`backend/cmd/storyrender`, started by the `indifferent-fun-story-pipeline` state machine, Spot first) renders it. The routes are listed under [Story videos](#story-videos). A user may have 2 videos in the making and start 10 a day; the limits are code defaults, not settings. Working files live under `storyvideo-work/` and expire after 7 days; the finished video stays under `storyvideo/` until the user deletes it. Setup is step 8 of the deploy list above; the record, the stages and what was and was not checked are in [`backend/internal/storyjob/README.md`](backend/internal/storyjob/README.md).
- **English only.** A search written only in Hindi or another Indian script is refused with `400`, because the providers return nothing for it and the empty answer would look like "no matching media". Mixed text is allowed.
- **Language.** Narration and the hook stay in the story's own language and script and are never translated. Keywords and descriptions are always English, because Pexels and Pixabay return nothing for Hindi.
- **Limits.** The story must be 30 to 5,000 characters (characters, not bytes). Each user gets 20 plans an hour, failed attempts included; past that the answer is `429` with `Retry-After`.
- **Waiting time on `429`.** Every `429` from these routes gives the seconds to wait twice: in the `Retry-After` header and in the body as `details.retryAfter`. Use the body in a browser; the page and the API are on different origins and the API does not expose `Retry-After` to scripts.
- **Errors.** `400` bad story, `429` over the hourly allowance, `502` the model's answer was not usable, `503` model busy or planner off, `504` model too slow. All but `400` and `429` are worth retrying.
- **Privacy.** The story is sent to the model and not stored or logged; only its length is.
- **Screens (phase 3, issue #192).** Signed-in pages at `/story` (paste a story) and `/story/:id` (the plan: edit each scene's narration, choose, replace or remove its picture with a search of Pexels and Pixabay through this API, then save). They are not linked from the navigation yet, so they are reachable by address only until the planner is switched on. Both are blocked in `robots.txt` and marked `noindex`. The code is in `frontend/src/app/pages/story/`; `describeProblem` there holds the wording for every failure the API can return, so a screen never shows a bare status code. Saving sends the revision the page loaded; if the plan changed elsewhere the page keeps the user's edits on screen, says nothing was saved, and offers to reload.

### Story videos
A confirmed plan becomes a finished MP4 (see [Story to video pipeline](#story-to-video-pipeline)). Every route needs sign-in except `limits`.
| Method | Path | Description |
|---|---|---|
| GET | `/story-videos/limits` | What an account may do: videos at once, videos a day, the longest video, and the voices for each language. No sign-in needed |
| POST | `/story-videos` | Make a video from `{planId, revision, voice?, caption?}`. Answers `202` with the `jobId`. Refused before anything is spent when a scene has no picture or the language or voice cannot be narrated |
| GET | `/story-videos` | The account's videos, newest first. `?planId=` narrows it to one plan |
| GET | `/story-videos/:id` | One video's `status` and `progress`, and on failure its `errorCode`, `failedStage` and a message that is fit to show. While it is being made it may also carry `delayedScene`: the lowest scene whose picture the file host is refusing to hand over right now, so the page can say why it is slow and offer to swap that picture (#311) |
| POST | `/story-videos/:id/cancel` | Stop a video that is being made |
| GET | `/story-videos/:id/download` | A short-lived link (15 minutes) to the finished MP4: `{url, filename, expiresInSeconds}` |
| DELETE | `/story-videos/:id` | Remove a finished or cancelled video and its files |
Over a limit the answer is `429` `RATE_LIMITED` with the seconds to wait in `details.retryAfter`. With no state machine configured (`STORYVIDEO_STATE_MACHINE_ARN` unset) `POST /story-videos` answers `503` and the other routes keep working.
### AI thumbnails

| Method | Path | Description |
|---|---|---|
| GET | `/shorts/:id/thumbnails` | Current status, stage, suggestions and selection |
| POST | `/shorts/:id/thumbnails` | Generate or regenerate (`{style?, format?}`); `202`, or `409` while running |
| POST | `/shorts/:id/thumbnails/select` | Save the chosen thumbnail (`{id}`) with the video |
| GET | `/shorts/:id/thumbnails/:thumbId/download` | Link that saves the JPEG |

## Testing and code quality

```bash
# Backend
cd backend
go test ./...
go vet ./...

# Frontend
cd frontend
npm test                  # Karma + Jasmine
npm run build             # production build
```

The backend uses property-based tests (`pgregory.net/rapid`) for parser, ranking validation, caption timing and rendering invariants, plus golden-image tests for the slide designs. CodeQL runs on pushes and pull requests to `main` and on a weekly schedule. The deploy scripts have their own tests, which run the real scripts against a stand-in for the `aws`, `docker` and `git` commands and touch nothing in AWS: `python3 -m unittest discover -s deploy/tests`.

## Security notes

- Passwords use bcrypt; refresh tokens are stored only as hashes.
- Access tokens are short-lived (15 minutes). Refresh tokens rotate on use and reuse revokes the token family.
- Uploads and downloads use short-lived presigned S3 URLs; the bucket blocks public access and is encrypted at rest.
- CORS is restricted to `https://indifferent.fun`, and authentication uses the `Authorization` header rather than cookies for API calls.
- Fargate render and thumbnail tasks run in a dedicated security group with no inbound rules and outbound HTTPS only. S3 and DynamoDB use gateway VPC endpoints.
- Secrets are supplied through environment variables and are never committed; `.env` files are ignored.
- Email sending uses a verified SES identity with bounce/complaint alarms.
- Stock-library API keys (Pexels, Pixabay) are used by the backend only and never sent to the browser. The render task reads them from SSM SecureString parameters, and the deploy scripts never print them.

## License

MIT License — see [LICENSE](LICENSE).
