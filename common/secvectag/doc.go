// Package secvectag provides a fast, non-blocking, concurrency-safe traffic
// tagging layer on top of github.com/yaklang/secvec for yaklang internal HTTP
// traffic (schema.HTTPFlow, MITM mirror, recorder, history analysis).
//
// Design goals
//
//   - Triage, not blocking: secvec is used to attach structured security tags,
//     a calibrated risk tier (T0_Benign .. T4_Critical), CWE identifiers and a
//     short Chinese explanation to a flow. Nothing here ever blocks forwarding.
//   - Hot-path friendly: normal traffic only runs the zero-allocation
//     secvec.Model.PredictFast2x fast path. The explanatory pass
//     (Predict2x + EnrichATTACK) is executed lazily and only for hits at or
//     above the configured minimum tier.
//   - Bounded work: static assets and oversized / binary bodies are short
//     circuited, request and response payloads are truncated (64 KB by default)
//     before scanning, and long text *request* bodies (4 KB .. 64 KB) are
//     localized with secvec.AnalyzeDocumentTopN so that injections hidden in
//     the middle of a document are still found. Response bodies are only
//     document scanned when Config.EnableRespLongDocScan is explicitly enabled;
//     the response side is otherwise covered by DissectHTTP + ResponseModel.
//     Parameters also run through secvec.FastScalarGate first, so clean numeric
//     scalars and UUIDs never reach the model.
//   - Concurrency safe by construction: a Tagger keeps an immutable snapshot of
//     its models in an atomic.Pointer. Readers never take a lock; online
//     false-positive suppression (AddVerifiedAllowlist) clones the model,
//     learns the verified benign prototype and atomically swaps the snapshot.
//   - Zero interference with existing behaviour: every tag produced here starts
//     with the "secvec:" prefix and callers must explicitly opt in before tags
//     are written back into a schema.HTTPFlow (see yakit's HTTPFlow auto-tag
//     switch), so historical Hash / Tags assertions are untouched by default.
//
// Typical usage:
//
//	tagger, err := secvectag.DefaultTagger()
//	if err != nil { ... }
//	res := tagger.ApplyToHTTPFlow(flow) // res.Tags is what got written
//	if res.IsAttack {
//		log.Infof("secvec: %s %s tier=%s", res.PrimaryLabel, res.PrimaryCWE, res.MaxTier)
//	}
package secvectag
