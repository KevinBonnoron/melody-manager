# 5. AI is optional for every listener

- Status: accepted
- Date: 2026-12-30

## Context

An assistant can turn a description into a playlist. It can also introduce a dependency on
another service, whose operator may see what a listener types and charge for each request.
Running a music server is not consent to either.

## Decision

**No ordinary Melody Manager feature may require AI.** Installation, startup, search, library
management, playlists and playback must work without a model, a key or a reachable provider.
An assistant may offer another way to do something, never replace the controls for doing it.

The operator chooses whether to configure a provider. That does not turn it on for anybody.
Each listener must know what is shared with the administrator's chosen AI service,
explicitly consent and be able to withdraw consent. Only administrators see connection
details, which may expose internal infrastructure. Changing the provider or model
requires fresh consent. Opening the assistant, consenting and using the rest of the
app make no request to a model.

With consent, Ask Melody sends recent prompts, the previous model reply and instructions
including available music sources and their search capabilities, never credentials.
External searches send keywords to the requested source or all compatible connected
sources. Results stay in the app and imports require an explicit choice.
Audio, listening history and ratings stay local. One revocable consent per account,
device and configured connection covers both conversation and read-only catalog
search. Before opting in, listeners must know the service can be external and can
receive details of matching tracks. Earlier consent to chat alone does not cover
this scope. Only bounded search results are shared, not the whole library or a
sample attached to every question. Each lookup is visible in the conversation.
All clients use the same server-side conversation and tool rules. The model can
propose only a fixed set of components. The server validates the proposal and
resolves it for the signed-in listener. It never feeds the rendered cards back
to the model. The client keeps an opaque continuation in memory, bound to that
listener and provider revision. No transcript is stored on the server.
Clients must wait for an explicit choice before applying changes or playing music.
Provider function calls are for read-only catalog searches, with the same limits
and validation as JSON requests. Actions are proposals, not provider commands.
They use the signed-in account's permissions and existing application controls.
Credentials belong in those controls, never in the conversation.

## Consequences

The assistant loads on demand. A missing provider, a timeout or an invalid answer affects
only the assistant. There is no automatic switch to a cloud provider. New assistant features
must preserve the non-AI path and cannot silently expand what leaves the server.
