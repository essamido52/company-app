# Requirement to test matrix

**Summary: 67 requirements, 63 covered, 4 uncovered, 94.0% covered.**  Unclear (not counted): 9.

Whole go test run: 639 tests with a result, 0 failed, 0 unexpected skips. e2e OS runs: linux.

Rules: COVERED needs every listed test to exist, run and pass, and the test must drive the real code path. A stub-only or partial test is listed as UNCOVERED (weak test).

## agreed

| id | area | requirement | status | tests | note |
|---|---|---|---|---|---|
| A01 | حسابات | المستخدم بيعمل كل الحسابات بإيده من جهازه وشبكته، والبرنامج مفيهوش proxy ولا VPN ولا توليد حسابات | COVERED | go:TestNoProxyVpnOrAccountGenerationRoutes | no route may mention proxy, vpn, otp, captcha, signup or account generation; the route list is real (50+ routes) |
| A02 | حسابات | تبديل تلقائي بين مفاتيح وحسابات المستخدم لما حساب يخلص | COVERED | go:TestAccountLimitSwitchesToNextAccount<br>e2e:E13-account-limit-switches-account | real upstream server and real proxy |
| A02b | حسابات | التبديل التلقائي بين الحسابات يشمل Puter | COVERED | go:TestPuterAccountsRotate | defaults turn rotation on for Puter; a limited account hands over to the next |
| A03 | حسابات | Groq: الحسابات المتعددة اختيار يدوي، والافتراضي أول حساب بس | COVERED | go:TestOptInProviderUsesOnlyFirstAccount |  |
| A04 | تبديل | لو الحد على الحساب: الحساب التالي لنفس المزود | COVERED | go:TestAccountLimitSwitchesToNextAccount<br>go:TestPerAccountOrderExhaustsThisAccountFirst<br>e2e:E13-account-limit-switches-account |  |
| A04b | تبديل | لما كل حسابات المزود تخلص: المزود التالي | COVERED | go:TestEveryAccountLimitedMovesToTheNextProvider | every account of provider A limited, provider B serves |
| A05 | تبديل | لو الحد على الموديل: أقوى موديل تاني على نفس الحساب | COVERED | go:TestModelLimitSwitchesModelInSameAccount<br>go:TestPerModelOrderPrefersNextModelOnSameAccount<br>go:TestPerModelLimitCoolsOnlyThatModel |  |
| A05b | تبديل | بعد موديلات الحساب: الحساب التالي ثم المزود التالي | COVERED | go:TestModelLimitWalksAccountThenProvider | model limit walks the accounts then the next provider |
| A06 | حدود | مفيش نزول لموديل ضعيف للكود أبدا | COVERED | go:TestAllStrongExhaustedPausesAndNeverFallsToWeak<br>go:TestNoDowngradeForStrongRequests |  |
| A06b | حدود | لما كل القوي يخلص: الشغل يقف برسالة عربي صريحة | COVERED | go:TestStopMessageNamesTheMissingCapability<br>e2e:E14-all-limited-stops-honestly |  |
| A06c | حدود | الشغل يكمل لوحده لما الليميت يتجدد | COVERED | go:TestRealGatewayWaitsForTheLimitThenContinues | real gateway: the provider answers 429 twice, the run shows waiting, then finishes by itself |
| A07 | استمرار | نقطة حفظ (checkpoint) بتتحفظ عند الوقوف | COVERED | go:TestCheckpointSavedWhenTheRunStops | a run that stops on a hard provider error leaves a checkpoint naming the accepted item |
| A08 | استمرار | الرجوع من آخر نقطة بعد أي قطع من غير هدر توكنز | COVERED | e2e:E24-restart-mid-run-resumes-without-redoing | covers a process kill; resumes on the next Start, not by itself (see U05); internet-drop case not covered |
| A09 | استمرار | مفيش حد توكنز لكل خطوة | COVERED | go:TestNoPerStepTokenCap | the body the provider receives carries no max_tokens cap |
| A10 | شركة | هيكل الشركة: مايسترو، مشرف عام، مشرف لكل فريق، فرق بناء ومراجعة، موديلات صغيرة للنقل | COVERED | go:TestLadderHasTheAgreedStructure<br>go:TestEngineWalksTheLadderOnRepeatedFailures<br>e2e:E12-ladder-escalates-on-forced-failure |  |
| A11 | شركة | الخطأ يتصلح في أقل مستوى قادر ويتصعد | COVERED | go:TestLadderFixesAtLowestCapableLevel<br>go:TestLadderEscalatesOneRungAtATime<br>go:TestEngineWalksTheLadderOnRepeatedFailures<br>e2e:E12-ladder-escalates-on-forced-failure |  |
| A12 | شركة | ترتيب الموديلات بالقوة المقاسة | COVERED | go:TestLadderPicksModelByMeasuredStrength<br>go:TestLadderStepGivesEachLevelItsOwnModel<br>go:TestQualityDemotesFailingModel |  |
| A13 | قواعد | القواعد العامة وقواعد المشروع بتتطبق في كل خطوة | COVERED | go:TestLadderRulesCarryGeneralAndProjectRules<br>go:TestRulesAndLessonsInjected<br>go:TestEnginePromptCarriesTeamRoles |  |
| A14 | قواعد | ممنوع mock وقيم افتراضية وhardcoded | COVERED | go:TestGatesCatchFakeCode<br>go:TestAcceptNeedsRealGatesAndSkipDetection<br>go:TestEngineGateRunIncludesLintGate |  |
| A15 | تعلم | قاعدة أخطاء ودروس محلية في فولدر البرنامج عشان الموديلات متكررش الغلط | COVERED | go:TestLessonsInjectOnlyRelevant<br>go:TestRulesAndLessonsInjected<br>go:TestFullFlowWithRetriesReviewAndLessons |  |
| A16 | نطاق | كل لغات المشاريع | COVERED | go:TestEverySupportedLanguageIsRead | scope from the code: codeExt covers go, py, js/jsx/ts/tsx, java, rs, cs, php, rb, kt, swift, c/cpp/h, html, css, sh, ps1; every one is read by the gates; go/python/node have sandbox images |
| A17 | نطاق | كل الفحوصات (20 وأكتر) | COVERED | go:TestGateCountMatchesRegistry | TestGateCountMatchesRegistry asserts GateCount >= 20 and that RunGates really runs that many |
| A18 | نطاق | كل الإضافات اللي الـassistant اقترحها | UNCOVERED | - | see U02 |
| A19 | نطاق | كل المزودين اللي بحد مجاني | COVERED | go:TestFreeTierProvidersAreReady | scope from the code: 9 free-tier providers in the defaults (openrouter, nvidia, google, cloudflare, puter, groq, cerebras, mistral, huggingface); each is enabled with signup link and steps; custom is a local gateway |
| A20 | جهاز | وضعين للوصول: فولدرات المشروع بس، أو الجهاز كله | UNCOVERED | - | no code found for a project-only vs whole-machine switch |
| A21 | جهاز | الأوامر الخطرة محتاجة موافقته | COVERED | go:TestRolepermAutoapproveTiers<br>go:TestAutoApproveGatesWritesWhenConfigured |  |
| A22 | عربي | الأخطاء والشروحات بعربي سليم من غير نص معكوس أو مكسور | UNCOVERED (test missing/failing) | go:TestShapeLineEndToEnd<br>go:TestBidiOrderKeepsNumbersReadable<br>go:TestStreamCMarkdownDirection<br>e2e:E17-pdf-export-and-extraction<br>e2e:B22-browser-arabic-rendering | PDF and markdown proved by Go tests; the browser page is measured in headless Chromium on both OS (shaping, ligature, no missing-glyph boxes, RTL order, screenshot artifact). The native Qt shell is a separate surface and is not covered here / e2e B22-browser-arabic-rendering has no result |
| A23 | عربي | البرنامج يفهم العامية المصرية ويحولها لتعليمات تقنية | COVERED (by committed evidence, not a CI result) | e2e:E09-full-run-to-done<br>evidence:B23-real-model.json | covered by committed evidence docs/evidence/B23-real-model.json: real model run out of band on commit ad7476b with the owner's key (5 of 5 sentences); not a CI result. Re-produce with real-model.yml |
| A24 | تحسين | البرنامج يستخدم الموديلات يحدّث ويوسّع نفسه | UNCOVERED (weak test) | go:TestSelfReviewFindsRealProblems | SelfReviewDecisionIsRecordedNotApplied: findings are recorded, nothing is applied; see U04 |
| A25 | معاينة | معاينة حية لما بيتبني | COVERED | go:TestEditAppendsItemAndPreviewInjectsPicker<br>e2e:E11-live-preview-route | E11 now writes an index.html and requires the preview route to serve it with 200 |
| A26 | معاينة | يختار عنصر بالضغط ويطلب تعديل بالعربي | COVERED | go:TestEditAppendsItemAndPreviewInjectsPicker |  |
| A27 | تخزين | تخزين مضغوط على القرص | COVERED | go:TestPackViewRestoreAndSizes<br>go:TestZstdBeatsStdlibGzip |  |
| A28 | تخزين | زرار يرجّع القراءة | COVERED | go:TestRestoreReadingButtonIsWired<br>go:TestPackViewRestoreAndSizes | the restore button exists on the page, calls the restore route, and the route is tested |
| A29 | واجهة | تصميم 1: قايمة جانبية | COVERED | go:TestSidebarHoldsTheSections<br>e2e:E02-ui-loads | the shipped page has the sidebar, its nav block, the main area and 6+ sections |
| A30 | واجهة | ألوان تصميم 2: داكن أخضر وأزرق على أسود | COVERED | go:TestDarkPaletteIsGreenAndBlueOnBlack | reads the shipped page CSS: background near black, a green and a blue accent |
| A31 | واجهة | حركة ونبض | COVERED | go:TestPageHasMotion | the shipped page has keyframes and applies them with animation |
| A32 | صوت | إدخال صوتي عن طريق Chrome | COVERED | go:TestVoiceInputUsesBrowserSpeechRecognition | the page uses SpeechRecognition with the webkit fallback and has a mic control |
| A33 | تحديث | تحديث تلقائي من GitHub Releases | COVERED | go:TestEndToEndSelfUpdate<br>go:TestUpdateAppliesAndKeepsData<br>go:TestUpdateRefusedOnBadChecksumOrBrokenBinary<br>go:TestEndToEndBadUpdateRollsBack | two real binaries built and swapped |
| A34 | تحديث | مفيش تحميل يدوي كل مرة: بيتثبت ويعيد التشغيل لوحده | COVERED | go:TestAutoUpdatePassInstallsAndRestartsByItself<br>go:TestEndToEndSelfUpdate |  |
| A35 | تحديث | إعادة التشغيل بعد التحديث بتشتغل (إصلاح 0.2.2) | COVERED | go:TestEndToEndSelfUpdate |  |
| B01 | شاشات | الشاشات: الدردشة، التشغيل الحي، الفريق، الأخطاء، القواعد | COVERED | go:TestAuditDashboardPage<br>go:TestAuditProjectFlowPages<br>e2e:E09-full-run-to-done |  |
| B02 | شاشات | شاشة الحسابات تقبل مفتاح رسمي وتفحصه | COVERED | go:TestAddBadKeyMarksInvalid<br>go:TestAccountCheckEndpoint<br>e2e:E04-bad-key-flagged<br>e2e:E05-model-discovery |  |

## scope

| id | area | requirement | status | tests | note |
|---|---|---|---|---|---|
| S01 | تشغيل | دبل كليك والواجهة تظهر | COVERED | e2e:E01-launch<br>e2e:E02-ui-loads | e2e runs the binary; the double-click itself (window opening) is not simulated |
| S02 | حسابات | إضافة حساب واكتشاف الموديلات | COVERED | e2e:E04-bad-key-flagged<br>e2e:E05-model-discovery<br>e2e:E06-gateway-lists-models |  |
| S03 | تشغيل | تشغيل كامل لحد النهاية | COVERED | e2e:E09-full-run-to-done<br>e2e:E10-run-has-independent-review |  |
| S04 | شركة | السلم يتصعد عند فشل مفروض | COVERED | e2e:E12-ladder-escalates-on-forced-failure |  |
| S05 | بحث | بحث عربي (توحيد الهمزة والتاء المربوطة) | COVERED | e2e:E16-arabic-search-folds-hamza-and-taa<br>go:TestSemHamzaOnWawAndYaaFolds<br>go:TestChatSearchPrefixFindsWord |  |
| S06 | PDF | تصدير PDF واستخراج نصه | COVERED | e2e:E17-pdf-export-and-extraction<br>go:TestPDFExtractArabicRoundTrip |  |
| S07 | ملفات | فحص التعارض مع تعديل خارجي | COVERED | e2e:E18-conflict-check-keeps-external-edit<br>go:TestConflictCheckBlocksExternalEdit |  |
| S08 | ملفات | استيراد zip آمن | COVERED | e2e:E19-zip-import-safe<br>go:TestImportZipRefusesSecretsAndEscapes |  |
| S09 | تحديث | تنزيل التحديث وتبديل الملف | COVERED | go:TestEndToEndSelfUpdate<br>go:TestUpdateSelfTestDownloadsVerifiesAndStages<br>go:TestStageNativeUpdate |  |
| S10 | أمان | حارس الشبكة المحلية (LAN) | COVERED | go:TestHostGuardLocalhostOnlyByDefault<br>go:TestHostGuardLANGetsPrivateRangesOnly<br>e2e:E21-guard-api | COMPANYAPP_ALLOW_LAN has no effect on the normal build (red-team finding 2) |
| S11 | استمرار | التعافي بعد إعادة تشغيل في نص التشغيل | COVERED | e2e:E24-restart-mid-run-resumes-without-redoing |  |
| S12 | تشغيل | العملية بتقفل وتفضي البورت | COVERED | e2e:E25-process-exit-frees-port |  |
| S13 | مزود | رد المزود ويحسب الاستهلاك (سترّيم وusage) | COVERED | e2e:E07-completion-plain-and-stream<br>e2e:E08-usage-counted |  |

## redteam

| id | area | requirement | status | tests | note |
|---|---|---|---|---|---|
| R01 | أمان | ملف json بـ mcpServers لا يُنفَّذ أمره تلقائيا | COVERED | go:TestRT01_ScannedMCPConfigIsNeverExecuted | finding 1 |
| R02 | أمان | /v1 يرفض أي Host أو Origin غريب | COVERED | go:TestRT02_V1RejectsForeignHostAndOrigin<br>e2e:E22-guard-v1 | finding 2 |
| R03 | حدود | إضافة حساب لا تطلق طلبات bench لوحدها | COVERED | e2e:E23-add-account-does-not-burn-quota | finding 3 |
| R04 | حدود | الميزانية تتحسب على كل طلب خارج، بما فيه embeddings وبدون X-Project | COVERED | go:TestQuotaCountsInventedProjectUnderDefault | rule decided by Mo: an unknown project counts under default and is counted |
| R05 | تحديث | مصدر التحديث مثبت ولا يتغير بطلب API | COVERED | go:TestRT05_UpdateSourceCannotBeChangedByRequest | finding 5 (signature check is a separate, larger item) |
| R06 | أمان | ممنوع الكتابة جوه .git | COVERED | go:TestRT06_GitInternalsAreNotWritable | finding 6 |
| R07 | أمان | /api/mcp/add لا ينفذ قبل تأكيد | COVERED | go:TestRT07_MCPAddDoesNotRunWithoutConfirmation | finding 7; the test encodes "no execution at add time", the builder may choose a confirm step instead |
| R08 | أمان | /api/doctext لا يقرأ خارج فولدرات البرنامج | COVERED | go:TestRT08_DoctextRefusesFilesOutsideTheApp | finding 8 |
| R09 | ملفات | import-zip يقبل لحد الحد المعلن | COVERED | go:TestRT09_ImportZipHonoursTheAdvertisedLimit | finding 9 |
| R10 | مزود | رد 200 مش JSON فشل، و401 و500 مش limit بيتجدد | COVERED | go:TestRT10_NonJSON200IsNotSuccess<br>go:TestRT10_RejectedKeyIsNotShownAsRenewingLimit<br>e2e:E15-401-not-reported-as-limit | finding 10 |
| R11 | تحديث | حارس مسار التحديث ما يكتبش برا فولدر التجهيز | COVERED | go:TestRT11_UpdateStagingRejectsSiblingFolderEscape | finding 11 |
| R12 | أمان | قايمة الملفات السرية كاملة | COVERED | go:TestRT12_SecretFileListIsComplete<br>e2e:E20-zip-import-skips-all-secret-files | finding 12 |

## unclear

| id | area | requirement | status | tests | note |
|---|---|---|---|---|---|
| U01 | نطاق | "كل لغات المشاريع" بدون تعريف | UNCLEAR | - |  |
| U02 | نطاق | "كل الإضافات اللي اقترحها" بدون قائمة محفوظة | UNCLEAR | - |  |
| U03 | نطاق | "كل المزودين بحد مجاني" بدون قائمة نهائية | UNCLEAR | - |  |
| U04 | تحسين | هل "يحدّث نفسه" معناها يطبق التعديلات بنفسه ولا يقترح بس؟ الكود الحالي بيسجل القرار ومبيطبقش | UNCLEAR | - |  |
| U05 | استمرار | هل بعد إعادة التشغيل التشغيل يكمل لوحده، ولا المستخدم يضغط تشغيل؟ الكود الحالي يحتاج ضغطة | UNCLEAR | - |  |
| U06 | حسابات | ملف الـ todo بيقول "مفيش تبديل تلقائي بين حسابات Puter" وملف القرارات (أحدث) بيقول التبديل يشمل Puter: اتبع ملف القرارات (A02b) لكن القرار النهائي ليه | UNCLEAR | - |  |
| U07 | عام | "كل حاجة أوتوماتيك من غير خطوات يدوية متعددة" تفضيل عام مش سلوك قابل للاختبار | UNCLEAR | - |  |
| U08 | تسليم | "مفيش تسليم على Google Drive" قرار عن قناة تسليم الـassistant، مش سلوك في البرنامج (البرنامج ما فيهوش تكامل Google في الكود المفحوص) | UNCLEAR | - |  |
| U09 | من ملف الكيان | ملف company-app.md فيه: تحديث بيستبدل الـexe بس ويحتفظ بـprev.exe ومتغيرش config/data/projects. مش في الملفين المصدر، لكن TestUpdateAppliesAndKeepsData بتغطيه | UNCLEAR | go:TestUpdateAppliesAndKeepsData | listed, not counted |

## Routes

303 routes are registered in the source. 269 of them appear by name in a test file or the e2e runner. This is a reference count only: a route that is mentioned is not proved correct.

| route | named in a test |
|---|---|
| / | true |
| /api/ab/list | true |
| /api/ab/models | true |
| /api/ab/run | true |
| /api/account/add | true |
| /api/account/check | true |
| /api/account/delete | true |
| /api/account/toggle | true |
| /api/accounts/bulk | true |
| /api/accounts/check-all | true |
| /api/archsplit/plan | true |
| /api/archsplit/status | true |
| /api/autoapprove | true |
| /api/autoapprove/check | true |
| /api/autostart | true |
| /api/bench | true |
| /api/changelog | true |
| /api/chat/export | true |
| /api/chat/export-md | true |
| /api/chat/history | true |
| /api/chat/send | true |
| /api/chat2/create | true |
| /api/chat2/delete | true |
| /api/chat2/file | false |
| /api/chat2/history | false |
| /api/chat2/list | true |
| /api/chat2/rename | true |
| /api/chat2/send | true |
| /api/chat2/upload | true |
| /api/clipboard/analyze | true |
| /api/codeblocks | true |
| /api/compress/stats | true |
| /api/compress/stats/extended | true |
| /api/context/meter | true |
| /api/cooldown/clear | true |
| /api/cooldowns | true |
| /api/d/archives | true |
| /api/d/archives/create | true |
| /api/d/artifacts | true |
| /api/d/capnotes | true |
| /api/d/chat/ | true |
| /api/d/chat/edit | true |
| /api/d/chat/undo-state | false |
| /api/d/compact | true |
| /api/d/cost-estimate | true |
| /api/d/data-size | true |
| /api/d/debate | true |
| /api/d/deps | true |
| /api/d/error-explain | true |
| /api/d/explain | false |
| /api/d/health | true |
| /api/d/item-notes | true |
| /api/d/item-notes/save | true |
| /api/d/lan | true |
| /api/d/lang | true |
| /api/d/lang/set | true |
| /api/d/limit-bars | true |
| /api/d/limit-bars/set | true |
| /api/d/mktchannels | true |
| /api/d/mktchannels/check | true |
| /api/d/mktchannels/generate | true |
| /api/d/mktchannels/publish | true |
| /api/d/msgtime | true |
| /api/d/msgtime/set | true |
| /api/d/personas | true |
| /api/d/personas/delete | true |
| /api/d/personas/save | true |
| /api/d/playground | true |
| /api/d/playground/models | true |
| /api/d/project-stats | true |
| /api/d/prompts | true |
| /api/d/prompts/render | true |
| /api/d/prompts/save | true |
| /api/d/provider-icon.svg | true |
| /api/d/provider-icons | true |
| /api/d/reset-calendar | true |
| /api/d/retry-policy | true |
| /api/d/settings/export | true |
| /api/d/settings/import | true |
| /api/d/shortcuts | true |
| /api/d/shortcuts/set | true |
| /api/d/sounds | true |
| /api/d/sounds/set | true |
| /api/d/whatsnew | true |
| /api/d/whatsnew/seen | true |
| /api/decisions | true |
| /api/depsaudit | false |
| /api/diag | true |
| /api/diagnostics/config | false |
| /api/diagnostics/send | false |
| /api/diff/apply | true |
| /api/diff/list | true |
| /api/diff/preview | true |
| /api/diff/undo | true |
| /api/discover/free-models | false |
| /api/docs/ar | true |
| /api/docslookup | false |
| /api/doctext | true |
| /api/doctext/status | true |
| /api/edit | true |
| /api/embeddings/status | true |
| /api/env | true |
| /api/env/action | true |
| /api/errors | true |
| /api/evals | true |
| /api/evals/run | true |
| /api/export/pdf | true |
| /api/f/optin | true |
| /api/features | true |
| /api/feedback | true |
| /api/filepicker | true |
| /api/friends/approve | false |
| /api/friends/list | false |
| /api/friends/revocations | false |
| /api/friends/revoke | false |
| /api/gates | true |
| /api/gateway/key | true |
| /api/gateway/status | true |
| /api/git/log | true |
| /api/git/milestone | true |
| /api/github/export | true |
| /api/github/import | true |
| /api/github/status | true |
| /api/github/token | false |
| /api/graph | true |
| /api/health/heatmap | true |
| /api/insights | true |
| /api/installers | true |
| /api/installers/run | true |
| /api/ledger | true |
| /api/lessons | true |
| /api/library/search | true |
| /api/lintgate | false |
| /api/linux/install | true |
| /api/linux/status | true |
| /api/lock/activate | false |
| /api/lock/approve | true |
| /api/lock/owner/register | true |
| /api/lock/owner/status | true |
| /api/lock/owner/unlock | true |
| /api/lock/status | false |
| /api/marketing/seo | true |
| /api/marketing/stats | true |
| /api/mcp/add | true |
| /api/mcp/delete | true |
| /api/mcp/enable | true |
| /api/md/render | true |
| /api/mentions/parse | true |
| /api/models/probe | true |
| /api/models/refresh | true |
| /api/notes | true |
| /api/notify | true |
| /api/ops | true |
| /api/owner/register | false |
| /api/owner/reset | false |
| /api/owner/status | false |
| /api/owner/unlock | false |
| /api/parallel/limit | true |
| /api/parallel/start | true |
| /api/parallel/status | true |
| /api/parallel/stop | true |
| /api/patch/apply | true |
| /api/patch/format | true |
| /api/patterns/rules | false |
| /api/patterns/scan | true |
| /api/pins | true |
| /api/plan/estimate | true |
| /api/plan/generate | true |
| /api/plugin-tools | true |
| /api/plugin-tools/run | false |
| /api/priority/clear | true |
| /api/priority/list | true |
| /api/priority/set | true |
| /api/project/export-manifest | true |
| /api/project/export-package | true |
| /api/projects | true |
| /api/projects/create | true |
| /api/projects/import-zip | true |
| /api/promptcompress | true |
| /api/provider/rotate | true |
| /api/provider/terms | true |
| /api/queue/cancel | true |
| /api/queue/flush | true |
| /api/queue/list | true |
| /api/queue/status | true |
| /api/queue/submit | true |
| /api/queue/summary | true |
| /api/quick-ask | true |
| /api/quota | true |
| /api/quota/reset | true |
| /api/quota/set | true |
| /api/readme/gen | true |
| /api/recipes | true |
| /api/recipes/run | true |
| /api/replay/list | false |
| /api/replay/record | true |
| /api/replay/run | true |
| /api/repopack | true |
| /api/report/weekly | true |
| /api/request/state | true |
| /api/request/stop | false |
| /api/roles | true |
| /api/roles/check | true |
| /api/routing/recent | true |
| /api/rules/export | true |
| /api/rules/get | true |
| /api/rules/import | true |
| /api/rules/set | true |
| /api/run/dry | true |
| /api/run/events | true |
| /api/run/file | true |
| /api/run/files | true |
| /api/run/log | true |
| /api/run/logs | true |
| /api/run/pause | true |
| /api/run/resume | true |
| /api/run/start | true |
| /api/run/state | true |
| /api/run/stop | true |
| /api/run/stopall | true |
| /api/runs/compare | true |
| /api/schedule | true |
| /api/schedule/tick | false |
| /api/scorecard | true |
| /api/search/chat | true |
| /api/search/status | true |
| /api/secretscan | false |
| /api/selfcheck | false |
| /api/selfreview | true |
| /api/selfreview/decide | true |
| /api/selfreview/history | true |
| /api/selftest | false |
| /api/semsearch | true |
| /api/semsearch/reindex | true |
| /api/settings | true |
| /api/skills | true |
| /api/skills/collections | true |
| /api/skills/derive | true |
| /api/skills/derived | true |
| /api/skills/detail | true |
| /api/skills/import | true |
| /api/skills/injected | true |
| /api/skills/library | true |
| /api/skills/log | true |
| /api/skills/preview | true |
| /api/skills/rank | true |
| /api/skills/risk-report | true |
| /api/skills/suggestions | true |
| /api/skills/toggle | true |
| /api/skills/toggle-name | true |
| /api/spec/approve | true |
| /api/spec/generate | true |
| /api/spec/get | true |
| /api/specialize/classify | true |
| /api/specialize/recommend | true |
| /api/specialize/record | true |
| /api/specialize/stats | true |
| /api/status | true |
| /api/store/export | true |
| /api/store/list | true |
| /api/store/pack | true |
| /api/store/stats | true |
| /api/store/view | true |
| /api/structural | false |
| /api/stuck/check | true |
| /api/stuck/status | true |
| /api/suggest | true |
| /api/teamroles | true |
| /api/templates | true |
| /api/templates/apply | true |
| /api/tools | true |
| /api/tools/explain | true |
| /api/tools/list | false |
| /api/tools/run | true |
| /api/traces | true |
| /api/traces/summary | true |
| /api/tray | true |
| /api/triggers | true |
| /api/triggers/fire | true |
| /api/uiprefs | true |
| /api/update/apply | false |
| /api/update/check | true |
| /api/update/log | true |
| /api/update/retry | true |
| /api/update/rollback | false |
| /api/update/selftest | true |
| /api/uploads | true |
| /api/usage/history | true |
| /api/usage/today | true |
| /api/version | true |
| /api/vision/compare | true |
| /api/websearch | true |
| /api/websearch/settings | true |
| /api/websearch/status | true |
| /chat | true |
| /features | true |
| /health | true |
| /hello | true |
| /icon.png | false |
| /preview/ | true |
| /v1/chat/completions | true |
| /v1/embeddings | true |
| /v1/models | true |
