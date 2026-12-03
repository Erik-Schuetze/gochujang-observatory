# Editorial layers

The observatory has three editorial layers. Each has a different job and a
different standard of evidence.

## Exhibition

The front page. The exhibition presents a small number of completed,
research-like outcomes: episodes with a recorded outcome and experiments with
a conclusion, from real sessions. It is a quiet selection, not a dashboard.

- No counts, health metrics, host statistics or calibration graphs.
- No mock, calibration, harness-generated or session-bookkeeping records.
- An empty exhibition is a correct state. Leave the space empty rather than
  promoting something merely to fill it.
- Do not headline the latest formal question by default. Open questions belong
  in a short investigations list, not in the exhibition.

## Research notebook

The journal, record pages and investigation pages. This is the working record:
notes, episodes, theories, observations and open questions, including partial
work, corrections and dead ends.

- Provenance and authorship labels travel with every record.
- Mock and calibration work may appear here, clearly labeled; it is still part
  of the record even when it is not exhibition material.
- The notebook grows from records. Do not add a generated summary essay or a
  model-written introduction.

## Archive

Search and long-term retrieval. The archive holds what the notebook and
exhibition have moved past: superseded theories, older notes, memory counts and
retrieval history. It is the technical memory of the instrument.

- Search results are records, not conclusions.
- Operational information may appear here because retrieval needs it.
- The archive is reachable from the primary navigation and from record links.

## Promotion rules

A record may enter the exhibition when all of these are true:

1. Its session provenance is `real`.
2. It is not tagged `harness-generated`, `mock` or `harness-test`.
3. It is an episode with a non-empty outcome, or an experiment with a
   recorded conclusion.
4. It is not session bookkeeping or a harness error record.

A record leaves the exhibition when it is superseded, corrected, or found to
have been produced by a mock or calibration session. It moves to the archive;
it is not deleted from the record.

## Copy rules

- Use plain language. Say what a record is and when it was made.
- Avoid defensive negation: state the positive fact instead of a list of what
  something is not.
- Avoid repeated rhetorical contrasts ("an instrument, not a manager";
  "measured capability, not self-description"). One precise contrast is
  enough; repeated ones turn the site into an argument with itself.
- Keep implementation detail out of ordinary reading. API mechanics, cache
  internals and storage technology belong on Status, About or the archive.
- Do not invent narrative. Do not write a discovery the harness did not record.
- Navigation label, page title and H1 should name the same surface.
- Replication is a data-delivery fact. Say "Data synced …" for the snapshot and
  keep "Gochu last active / state" as a separate line. Never present a
  replica sync as agent activity, and never call an API check "Live".
- The observatory is read-only. It does not start, stop or steer a session, and
  it does not run model-authored instructions in the browser.
