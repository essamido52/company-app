// The one registry of the native UI checks that replaced the retired web page's browser
// coverage. Each id is what native/run_native_checks.py reports into e2e-results.json and
// what docs/requirements.tsv points at, so a requirement row and a real check stay tied
// together. The Python runner reads this list (`node src/scripts/native-checks.mjs --list`)
// instead of keeping its own copy; src/app/reqrefs_test.go resolves e2e ids by reading the
// text of src/scripts/*.mjs, so the ids live here where the whole repo can see them.
// A check marked gap is one whose requirement is not built yet: it still runs and reports
// pass=false so the requirement matrix shows the row UNCOVERED, but it does not fail the gate.
export const NATIVE_CHECKS = [
  { id: 'N-a99-ratings', file: 'test_a99_ratings_native.py', requirement: 'A99' },
  { id: 'N-a103-ctrl-j', file: 'test_a103_ctrl_j_native.py', requirement: 'A103' },
  { id: 'N-a107-provider-guess', file: 'test_a107_provider_guess_native.py', requirement: 'A107' },
  { id: 'N-a109-retry-with-note', file: 'test_a109_retry_with_note_native.py', requirement: 'A109' },
  { id: 'N-a113-feature-cards', file: 'test_feature_cards.py', requirement: 'A113' },
  { id: 'N-a114-every-page-opens', file: 'test_a114_every_page_opens_native.py', requirement: 'A114' },
  { id: 'N-a115-button-feedback', file: 'test_button_feedback.py', requirement: 'A115' },
  { id: 'N-a116-privacy-names-connections', file: 'test_a116_privacy_names_connections_native.py', requirement: 'A116', gap: 'the native settings page never names the languages it scans or the only outbound connections yet (builder item)' },
  { id: 'N-a119-project-required', file: 'test_a119_project_required_native.py', requirement: 'A119' },
];

if (process.argv.includes('--list')) {
  process.stdout.write(JSON.stringify(NATIVE_CHECKS) + '\n');
}
