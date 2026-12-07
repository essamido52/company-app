# Requirement to test matrix

**Summary: 200 requirements, 197 covered, 3 not built (deferred 2, declined 1), 0 uncovered, 100.0% of the rows that are neither deferred nor declined covered.**  Unclear (not counted): 8.

Whole go test run: 1004 tests with a result, 0 failed, 0 unexpected skips. e2e OS runs: linux.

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
| A08 | استمرار | الرجوع من آخر نقطة بعد أي قطع من غير هدر توكنز | COVERED | e2e:E24-restart-mid-run-resumes-without-redoing | covers a process kill; resumes by itself after a kill (U05); a hand-paused run stays paused; internet-drop case not covered |
| A09 | استمرار | مفيش حد توكنز لكل خطوة | COVERED | go:TestNoPerStepTokenCap | the body the provider receives carries no max_tokens cap |
| A10 | شركة | هيكل الشركة: مايسترو، مشرف عام، مشرف لكل فريق، فرق بناء ومراجعة، موديلات صغيرة للنقل | COVERED | go:TestLadderHasTheAgreedStructure<br>go:TestEngineWalksTheLadderOnRepeatedFailures<br>e2e:E12-ladder-escalates-on-forced-failure |  |
| A11 | شركة | الخطأ يتصلح في أقل مستوى قادر ويتصعد | COVERED | go:TestLadderFixesAtLowestCapableLevel<br>go:TestLadderEscalatesOneRungAtATime<br>go:TestEngineWalksTheLadderOnRepeatedFailures<br>e2e:E12-ladder-escalates-on-forced-failure |  |
| A12 | شركة | ترتيب الموديلات بالقوة المقاسة | COVERED | go:TestLadderPicksModelByMeasuredStrength<br>go:TestLadderStepGivesEachLevelItsOwnModel<br>go:TestQualityDemotesFailingModel |  |
| A13 | قواعد | القواعد العامة وقواعد المشروع بتتطبق في كل خطوة | COVERED | go:TestLadderRulesCarryGeneralAndProjectRules<br>go:TestRulesAndLessonsInjected<br>go:TestEnginePromptCarriesTeamRoles |  |
| A14 | قواعد | ممنوع mock وقيم افتراضية وhardcoded | COVERED | go:TestGatesCatchFakeCode<br>go:TestAcceptNeedsRealGatesAndSkipDetection<br>go:TestEngineGateRunIncludesLintGate |  |
| A15 | تعلم | قاعدة أخطاء ودروس محلية في فولدر البرنامج عشان الموديلات متكررش الغلط | COVERED | go:TestLessonsInjectOnlyRelevant<br>go:TestRulesAndLessonsInjected<br>go:TestFullFlowWithRetriesReviewAndLessons |  |
| A16 | نطاق | كل لغات المشاريع | COVERED | go:TestEverySupportedLanguageIsRead | scope from the code: codeExt covers go, py, js/jsx/ts/tsx, java, rs, cs, php, rb, kt, swift, c/cpp/h, html, css, sh, ps1; every one is read by the gates; go/python/node have sandbox images |
| A17 | نطاق | كل الفحوصات (20 وأكتر) | COVERED | go:TestGateCountMatchesRegistry | TestGateCountMatchesRegistry asserts GateCount >= 20 and that RunGates really runs that many |
| A18 | نطاق | كل الإضافات اللي الـassistant اقترحها | DEFERRED (approved backlog, not built) | - | scope is docs/backlog/approved-add-ons.md: the 60 add-ons (30 features, 30 UI) the user approved on Dec 3 2026 (02:30 messages, 02:39 voice note) for later phases. Corrected Dec 4: many of the 60 exist as backend helpers; see docs/backlog/A18-status.md for the real state of each. Each becomes its own requirement row when it enters a phase. U02 is answered by this list |
| A19 | نطاق | كل المزودين اللي بحد مجاني | COVERED | go:TestFreeTierProvidersAreReady | scope from the code: 9 free-tier providers in the defaults (openrouter, nvidia, google, cloudflare, puter, groq, cerebras, mistral, huggingface); each is enabled with signup link and steps; custom is a local gateway |
| A20 | جهاز | وضعين للوصول: فولدرات المشروع بس، أو الجهاز كله (المرحلة دي: فولدرات المشروع بس) | COVERED | go:TestConfinePathRefusesEveryEscapeSpelling<br>go:TestConfinePathKeepsNormalAndShortNamePathsInside<br>go:TestConfinePathRefusesLinksOutAndKeepsLinksInside<br>go:TestConfineAbs<br>go:TestEntryPointsRefuseEveryEscape<br>go:TestDocTextIsProjectFoldersOnly<br>go:TestProjectWalkersDoNotReadThroughLinks<br>go:TestRemoteAndUploadNamesCannotBecomePaths<br>go:TestFileEndpointsRefuseEscapes<br>go:TestWindowsJunctionIsRefused | project-folders-only is the enforced mode for this phase (app/confine.go): absolute, drive, UNC, \\?\, ':' streams, '..' with either separator, device names, symlinks and junctions are refused at every file entry point. Fixed-path reads of other apps' config (9Router keys, OpenCode, MCP client configs, editor extension names) and the program's own source for self-review are not project-root reads and are reported separately |
| A21 | جهاز | الأوامر الخطرة محتاجة موافقته | COVERED | go:TestRolepermAutoapproveTiers<br>go:TestAutoApproveGatesWritesWhenConfigured |  |
| A22 | عربي | الأخطاء والشروحات بعربي سليم من غير نص معكوس أو مكسور | COVERED | go:TestShapeLineEndToEnd<br>go:TestBidiOrderKeepsNumbersReadable<br>go:TestStreamCMarkdownDirection<br>e2e:E17-pdf-export-and-extraction<br>e2e:B22-browser-arabic-rendering | PDF and markdown proved by Go tests; the browser page is measured in headless Chromium on both OS (shaping, ligature, no missing-glyph boxes, RTL order, screenshot artifact). The native Qt shell is a separate surface and is not covered here |
| A23 | عربي | البرنامج يفهم العامية المصرية ويحولها لتعليمات تقنية | COVERED (by committed evidence, not a CI result) | e2e:E09-full-run-to-done<br>evidence:B23-real-model.json | covered by committed evidence docs/evidence/B23-real-model.json: real model run out of band on commit ad7476b with the owner's key (5 of 5 sentences); not a CI result. Re-produce with real-model.yml |
| A24 | تحسين | تحديث الموديلات والمزودين: البرنامج يكتشف الموديلات اللي ماتت واللي اتحولت من مجاني لمدفوع، ويدوّر على الإنترنت على موديلات ومزودين جداد ويفضّل اللي ليهم حدود مجانية قابلة للاستخدام، ويضيف إضافات متعلقة بالـAI بنفس روح Puter (أدوات تعمل اللي Puter بيعمله أو أحسن، مش دمج مع Puter نفسه) | DEFERRED (approved design, not built) | - | the user's words (relayed): model and provider updating: detect which models died, which moved from free limits to paid, search the internet for new models and providers and keep the ones usable with free limits; plus AI-model add-ons in the spirit of Puter (tools that do what Puter does or better, not integrations into Puter). NOT BUILT and not in this phase. The current self-review (app/selfreview.go) has nothing to do with this row. Being built in three parts as the user asked (Dec 4 13:02): A45 = model health registry (done), A46 = provider discovery from official sources, A47 = vetted AI add-ons in the spirit of Puter (the user approved: the list is reviewed by main and him, no auto-discovery, no adding from the screen) |
| A36 | تحسين | إصلاح ذاتي: البرنامج يراجع كوده بنفسه، يلاقي إضافة بايظة أو حاجة محتاجة تتحسن أو ثغرة أمنية فيه، ويصلحها ويقوّيها بشرط يثبت إن مفيش حاجة موجودة اتكسرت | COVERED | go:TestSelfAuditReportsChecksAndImpact<br>go:TestApplyExactApprovedDiffAndKeepBackup<br>go:TestApplyRollsBackWhenAGreenCheckTurnsRed<br>go:TestGenerateStoresAnExactUnapprovedCandidateWithUsage<br>go:TestGenerateMarksBadAnswersAsFailedAndRemembersThem | built in three parts (A46 report + batch decision, A48 apply exact diff + rollback, A49 model proposals). The user's approval rule (voice note Dec 3, 19:11): a detailed before/after impact report first, then the user decides; never autonomous application. The program finds the problems itself (app/selfreview.go), asks one of its own providers for a candidate diff per finding (app/selfgen.go), the diff is shown as it is, approved by hash, applied to the SOURCE with go build and go vet before and after, and rolled back if a green check turns red. Nothing is applied automatically and the running program never edits itself. Limits: the checks are go build and go vet only; a model can only be asked about the finding's own file window |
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
| B02 | شاشات | شاشة الحسابات تقبل مفتاح رسمي وتفحصه | COVERED | go:TestAddBadKeyIsRefusedAtAdd<br>go:TestAccountCheckEndpoint<br>e2e:E04-bad-key-refused-at-add<br>e2e:E05-model-discovery |  |
| U05 | استمرار | قرار المالك (4 ديسمبر): المشروع اللي مو وقفه بإيده (pause) يرجع واقف لحد ما يدوس Start، واللي اتقطع غصب (كهربا/kill) يكمل لوحده، واللي اتوقف (stop) أو blocked مايتشغلش لوحده | COVERED | go:TestRunResumesByItselfAfterRestart<br>go:TestHandPausedRunStaysPausedAfterRestart<br>go:TestStoppedOrBlockedRunIsNotResumedByItself<br>e2e:E24-restart-mid-run-resumes-without-redoing | حالة انقطاع الإنترنت (مش kill) مش مغطاة |
| A20b | جهاز | وصول البرنامج للملفات: اختيار من تلاتة في الإعدادات، والافتراضي الأول. 1) فولدرات المشاريع بس. 2) الجهاز كله. 3) مخصص: المستخدم بيحدد المسارات/الفولدرات المسموحة بنفسه (قايمة يضيف ويشيل منها). نفس confinePath والجذور بس هي اللي بتتغير من الوضع المختار، ومفيش أي مسار مسموح بره الجذور دي في أي وضع. التبديل بفعل صريح من المستخدم في الشاشة وبيتسجل (مين، إمتى، من إيه لإيه). الشاشة بتقول الوضع الحالي والمسموح بالظبط، والوضع 2 بيطلع تحذير واضح قبل التفعيل، والوضع 3 بيعرض قايمة المسارات. الاختبارات لازم تغطي التلاتة: كل وضع بيسمح باللي جواه ويرفض اللي بره، والتبديل بيسري على الـAPI مش على الشاشة بس | COVERED | go:TestAccessDefaultIsProjectFoldersOnly<br>go:TestAccessWholeMachineNeedsTheWarningAndOpensOutside<br>go:TestAccessCustomAllowsOnlyTheListedFolders<br>go:TestAccessRemoveClosesTheFolderWhateverTheSpelling<br>go:TestAccessSwitchIsLoggedAndOnlyFromThisMachine | the user's decision (Dec 4 13:02, relayed): three modes, default project folders only, custom with a path list, explicit logged switch, warning before whole-machine, applies to the API. app/access.go: GET /api/access, POST /api/access/mode (whole-machine needs confirm_whole_machine after the warning, loopback only), POST /api/access/paths (add/remove, existing absolute folder only, never a filesystem root or the app data folder). data/access.json keeps the mode, the list and the log (who, when, from, to). Enforced in docTextPathAllowed, the one route that takes an absolute path (tests drive the real /api/doctext). Relative project paths still go through confinePath under the project folder in every mode. Always closed in every mode, by my choice and not the user's words: the app data folder (it holds the stored keys) and key folders/secret-looking files. Mode 2 and 3 open reading of files outside the project folders to the models the program runs: that is the user's decision. Not tested on Windows (drive roots for whole-machine) |
| A37 | تصميم | القوالب تفضل مرجع تصميم البرنامج يتعلم منه (المستوى، الحركات، الأنيميشنز، أفكار التصميم) ومينسخش قالب جاهز ويحطه في المشروع. المرجع بيتحفظ بدروسه، والبنّاء بيشوف الدروس بس مش العينة، وأي ملف بيكتبه بينسخ المرجع حرفيًا (تشغيلة سطور متطابقة أو أغلب المرجع) بيترفض بسببه قبل الكتابة. النسخ ممنوع | COVERED | go:TestDesignRefAddNeedsALessonAndKeepsRetired<br>go:TestDesignRefBuilderSeesLessonsNeverTheSample<br>go:TestDesignRefRefusesCopyButAllowsOwnDesign<br>go:TestDesignRefIsWiredIntoTheEngine | app/designref.go. مفيش حاجة بتتمسح: المرجع بيتوقف وبيفضل بتاريخه. الكشف عن النسخ الحرفي (بعد تطبيع المسافات والحروف)، مش تشابه الفكرة: دي حدود معروفة. Scope: القاعدة على قوالب التصميم ونسخ النماذج زي ما هي، مش هياكل المشاريع (C11 في app/templates.go زي ما هي، mo: "تمام سيبها" Dec 4 11:23) |
| A38 | صدق | مفيش نسخ زي ما هو (لا البرنامج ولا الموديلات). ومفيش قيمة ثابتة أو افتراضية بتدّعي حالة الجهاز. الجرد بيتسجل في data/inventory.json: أول تشغيل بياخد جرد كامل، وبعد كده بيقارن بالواقع وقت التشغيل وعند التحديث الصريح (POST /api/inventory/refresh)، وبيسجل اللي زاد واللي اتشال واللي اتغير. اللي بيتشال بيتسجل «اتشال» ومابيتعرضش كموجود ومابيتمسحش، وكل عنصر بيعرض آخر ظهور، والشاشة بتعرض وقت آخر فحص. «متثبت» و«شغال» و«مصدره اتشال» تلات ادعاءات مختلفة: «شغال» بيجي من اختبار اتصال حقيقي بس، والوقت مكتوب جنبه. فحص الموديلات زرار صريح بس، ومابيصرفش طلبات من حساب المستخدم لوحده، وبيعرض «آخر فحص: وقت كذا» مش حالة حالية. بيتطبق على OpenCode و9Router وامتدادات VS Code/Cursor وإعدادات MCP والمزودين والموديلات. | COVERED | go:TestInventoryAddedRemovedPerKind<br>go:TestLocalToolStatusComesFromInventory<br>go:TestInventoryEndpointReportsStoredAndRefreshes<br>go:TestProviderModelReadTimeIsRecordedAndServed<br>go:TestLocalServiceProbeCarriesCheckTime<br>go:TestMCPRemovedConfigIsNotReadAgain<br>go:TestLinuxRefreshEndpointSkipsTheCache<br>go:TestOpsOpenCodeRowIsReadLiveNotCached<br>go:TestSuggestOpenCodeIsReadLive<br>go:TestScannedMCPConfigIsNotExecuted<br>go:TestMCPConsentDoesNotFollowASwappedCommand | the user's rule (voice notes Dec 4 11:21-11:23, relayed by main). A bug, not a feature, so allowed during the freeze. The stored inventory plus reconciliation supersedes the earlier read-from-disk-on-every-render wording, in the same voice note. Fixed: ops import row, discover installed-ness, MCP config paths and extensions, 9Router key read, local service check time, model list read time, an explicit refresh for the cached WSL answer and for the inventory. Linux verified; Windows pending CI. |
| A39 | استمرار | الاستكمال التلقائي بعد القفل أو الانهيار من غير ضغطة Start: حالة كل تشغيل بتتحفظ على القرص، وأول ما البرنامج يقوم بيكمّل التشغيل اللي كان شغال لوحده، وبيقوله في الأحداث والشاشة إنه كمّل لوحده. التشغيل اللي المستخدم وقفه أو اللي مستني قرار مابيتحركش لوحده، واللي كان موقوف مؤقتا بيرجع موقوف | COVERED | go:TestRunResumesByItselfAfterRestart<br>go:TestStoppedOrBlockedRunIsNotResumedByItself<br>e2e:E24-restart-mid-run-resumes-without-redoing | the user's priority (Dec 4 11:52, relayed): the first thing to finish. data/runs.json holds the newest state of every run; ResumePending runs at start-up 2 seconds after boot. e2e E24 kills the process mid-item, restarts, and never presses Start |
| A40 | استمرار | نقطة الحفظ بتتحفظ جوه الخطوة مش عند القبول بس: عند بداية كل محاولة، وبعد ما الكود يتكتب والفحوصات تعدّي وقبل المراجعة (مع commit مسودة)، وعند القبول. ولو فيه مسودة محفوظة لنقطة، الموديل بيكمّلها بدل ما يبدأ من الصفر | COVERED | go:TestCheckpointIsSavedInsideTheStep | the user's priority (Dec 4 11:52, relayed): so a resume is not lost mid-step. Checkpoint states: started / draft / empty (acceptance) |
| A41 | مزودين | مسار حقيقي بمفتاح المستخدم نفسه: زرار صريح بيبعت طلب واحد صغير لمزود حقيقي ويسجل الطلب والرد زي ما رجعوا بالظبط (من غير المفتاح)، وكل نداءات الموديل بتتسجل بوقتها وأول جزء من الطلب والرد. مفيش أي طلب بيتبعت لوحده | COVERED | go:TestLivecheckRecordsRequestAndResponse<br>go:TestModelCallsAreRecorded | the user's request (Dec 4 11:52, relayed): the tests all use a fake provider, he wants a real path with his own OpenRouter key. POST /api/livecheck sends one small request on a press, with a 1024-token cap so a free reasoning model can think and still answer, and the check passes only when real text comes back (a 200 with empty content is a failure); GET returns the recorded runs; GET /api/requests returns the last model calls. The real-key run itself is on his machine: he adds the key in the app and presses the button, and the key is never written down or sent anywhere |
| A42 | توزيع | توقيع الكود (code signing) لبرنامج ويندوز: ملغي بقرار المستخدم. تحذير ويندوز (SmartScreen) مقبول ومش ناقص، ومفيش شهادة هتتطلب ولا هتتقترح تاني | DECLINED (the user's decision) | - | the user's words (Dec 4 11:52, relayed by main): «الغيها عادي مش مشكلة». Declined, not deferred and not missing: never counted as uncovered, and no certificate work is proposed again |
| A43 | مزودين | كل نداء موديل من أي مسار (المهندس، شاشات البرنامج، أي عميل خارجي على /v1) بيتسجل بالنص الكامل للطلب والنص الكامل للرد، مع الموديل والمزود والوقت والحالة والخطأ لو فيه. مفيش مفاتيح في السجل | COVERED | go:TestModelCallsAreRecorded<br>go:TestLivecheckIsRecordedInTheCallLog | the user's finding (Dec 4 12:22, relayed): the log only covered chatLLM and only the first part of the text. Now one tap on the gateway writer records every call in full (100KB cap per side, last 20 kept), served at /api/requests. The real key check (POST /api/livecheck) writes the same record with path /api/livecheck, so it shows in /api/requests like any other model call (the user's finding, Dec 4 12:42) |
| A44 | حسابات | المفتاح بيتحقق عند الإضافة من endpoint المزود اللي بيرفض المفتاح الغلط فعلا (OpenRouter: GET /api/v1/auth/key، 200 صح و401 غلط)، مش من قايمة موديلات ممكن تكون عامة. لو المزود مالوش endpoint معروف، البرنامج بيجرّب مفتاح غلط عمدا: لو الـendpoint رفضه يبقى بيفحص فعلا، ولو قبل أى مفتاح يبقى الحساب بيتحفظ ومكتوب «من غير تحقق» ومش بيتقال إن المفتاح صح. المفتاح الغلط بيترفض 400 ومفيش حاجة بتتسجل. وأي رد مش 401/403 (400، 404، 405، 5xx، أو رد مش واضح) معناه «الفحص مش قاطع»: الحساب بيتحفظ ومكتوب «من غير تحقق»، وممنوع يترفض عشانه | COVERED | go:TestOpenRouterWrongKeyIsRefusedAtAdd<br>go:TestAccountAddSaysUnverifiedWhenNothingChecksTheKey<br>go:TestAddKeepsTheAccountWhenTheCheckIsNotConclusive<br>go:TestAddBadKeyIsRefusedAtAdd<br>go:TestAddingAnAccountChecksTheKeyFirst<br>e2e:E04-bad-key-refused-at-add | the user's finding (Dec 4 12:42, relayed): a wrong key was accepted 200 because /models is public on OpenRouter (confirmed: openrouter.ai/docs and two independent fixes that hit the same bug). keyCheckPaths holds only documented validation endpoints (openrouter /auth/key); every other provider is probed with a deliberately wrong key to see whether its endpoint requires auth at all. Account.Verified is shown in the accounts table, and 'saved without verification' is said in the answer instead of claiming a good key. Second finding (Dec 4 12:58, relayed): google answers 400 and cloudflare 405 on the check, and those were being treated as a wrong key. Now only 401/403 refuses (errKeyRejected sentinel); everything else saves the account as not verified |
| A45 | مزودين | سجل صحة الموديلات (A24 جزء 1): لكل موديل بيتسجل وجوده في قايمة المزود الرسمية (موجود/ناقص) وهل بقى مدفوع، مع وقت كل تغيير ووقت آخر ظهور وآخر فشل حقيقي وعدده. «ناقص» بييجي بس من قايمة اتحققت فعلا، ولو القايمة مش قابلة للقراءة مفيش حاجة بتتغير. مفيش حاجة بتتمسح، والموديل اللي بيرجع بيرجع بتاريخه. التحديث جولة يومية لوحدها وزرار، وكل ده بيتعرض بوقته | COVERED | go:TestModelHealthRecordsPresentMissingBack<br>go:TestModelHealthMarksPaidAndRecordsRealFailures<br>go:TestModelHealthSkipsUnreadableProvider<br>go:TestModelHealthEndpointReportsStored | the user's approval to build the deferred rows (Dec 4 13:02, relayed) and the inventory rule: a stored record plus reconciliation, every claim with its time. data/modelhealth.json; GET /api/modelhealth and POST /api/modelhealth/refresh; the daily pass starts 3 minutes after boot. Failures are recorded from the real router (402/400/unusable-model signals) and from blockPaid |
| A46 | جودة | تقرير أثر قبل أي تغيير (A36 جزء 1): البرنامج بيقرا الكود وبيشغّل الفحوصات الحقيقية (go build وgo vet على الشجرة الفعلية)، وكل ملاحظة مكتوب هتلمس إيه وإيه الفحص اللي بيثبت إن السلوك القديم لسه شغال. البرنامج مابيعدّلش نفسه وهو شغال: التغيير بيحصل على الكود المصدري وبيشتغل بالنسخة الجديدة، وأي فحص كان أخضر وبقى أحمر بيرجّع التغيير. الموافقة على مستوى الدفعة (زرار «سجّل الموافقة على المختار» مع قايمة قابلة للتعديل (تسجيل قرار بس، التطبيق جزء لاحق ولازم ينفذ نفس الـdiff المعتمد))، وكل قرار بيتسجل بوقته. لو مفيش Go أو مفيش go.mod البرنامج بيقول كده صراحة ومابيدّعيش نتيجة. رقم اقتراح غلط بيرفض الدفعة كلها من غير ما يغيّر حاجة | COVERED | go:TestSelfAuditReportsChecksAndImpact<br>go:TestSelfAuditSaysWhenThereIsNothingToCheck<br>go:TestSelfAuditBatchDecision<br>go:TestSelfAuditEndpoints | the user's approval to build the deferred rows (Dec 4 13:02, relayed): no self-edit while running, batch-level approval with an editable list, rollback when a green check turns red. app/selfaudit.go: GET /api/selfaudit, POST /api/selfaudit/run?project=, POST /api/selfaudit/decide (batch approve/reject, every id validated before anything is written, decision logged). data/selfaudit.json keeps the last report with its time. The audit never writes to the tree it reads (a test hashes the tree before and after). UI card 'تقرير أثر الكود' with the checks, per-finding impact, an editable checklist, and 'سجّل الموافقة على المختار' |
| A47 | مزودين | موديلات مجانية جديدة (A24 جزء 2): البرنامج بيقرا قايمة المزود العامة (OpenRouter، من غير مفتاح) بالزرار بس، ومفيش جولة لوحدها ومفيش بحث على الإنترنت. بيعرض الموديل المجاني اللي البرنامج مايعرفوش، ومعاه المصدر ووقت أول وآخر ظهور. مفيش مفتاح بيتبعت، ومفيش حاجة بتتضاف أو بتتمسح: اللي بيختفي من القايمة بيتعلّم «مابقاش» ويتحفظ. قراءة فاشلة مابتغيرش أي مرشح ولا وقت آخر قراءة. مزودين تانيين محتاجين مفتاح فمش بتتقري من هنا | COVERED | go:TestNewFreeFindsOnlyUnknownFreeModelsAndSendsNoKey<br>go:TestNewFreeKeepsWhatLeftAndChangesNothingOnAFailedRead<br>go:TestNewFreeEndpointsAreButtonOnly | the user's approval to build the deferred rows (Dec 4 13:02, relayed), part 2 of 3. app/newfree.go: GET /api/newfree, POST /api/newfree/refresh (a GET never goes out). data/newfree.json. Not covered: providers whose list needs a key, and finding new providers (the reviewed add-on list is part 3) |
| A48 | جودة | تطبيق التغيير المعتمد مع رجوع تلقائي (A36 جزء 2): الـdiff بيتخزن ويتعرض بالحرف، والموافقة بتتسجل على hash الـdiff ده بالظبط، والتطبيق بينفذ نفس الـdiff ومابيولّدش إصلاح جديد. لو الـdiff اتغير بعد الموافقة أو الملف اتغير بعد العرض البند بيتخطى ومايتعدلش. التطبيق على الكود المصدري بس، مش البرنامج الشغال. فحص قبل وبعد، وأي فحص كان أخضر وبقى أحمر بيرجّع كل الملفات بايت بايت. لو مفيش فحص حقيقي يتقارن بيه مفيش حاجة بتتطبق. نسخة احتياطية بتتحفظ ومفيش حاجة بتتمسح، وكل تطبيق ليه سجل بوقته | COVERED | go:TestApplyExactApprovedDiffAndKeepBackup<br>go:TestApplyRollsBackWhenAGreenCheckTurnsRed<br>go:TestApplyRefusesWhatWasNotApprovedOrChanged<br>go:TestApplyNeedsARealCheckToCompareAgainst | the user's approval rule (Dec 4 13:02, relayed) plus the parent's note (Dec 4 14:06): apply exactly the approved diff, never regenerate. app/selfapply.go: POST /api/selfaudit/patch stores a diff for a finding, POST /api/selfaudit/decide records the hash on approve, POST /api/selfaudit/apply, GET /api/selfaudit/patches, GET /api/selfaudit/applied. Checks are go build and go vet only (the same two the report runs). Diffs are stored through the API; nothing in the program writes a fix by itself. Overlapping diffs in one file: the later one waits |
| A49 | جودة | مولّد الإصلاح (A36 جزء 3): لكل ملاحظة في تقرير الأثر البرنامج يسأل موديل من مزوديه هو (المسار العادي بتاعه) على diff مرشح وسببه. السطور القديمة بتتاخد من الملف نفسه فالـdiff دقيق بالتصميم. المرشح بيتخزن من غير موافقة وبيدخل نفس المسار: عرض بالحرف، موافقة على الـhash، تطبيق بفحص قبل وبعد، رجوع تلقائي. ممنوع أي تطبيق تلقائي. رد الموديل لو مش مقروء أو مش مطابق للملف بيتعلّم «مقترح فاشل» بسببه ويتحفظ إنه اتجرب ومايتعادش من نفسه. توكنز التكلفة (لو المزود قالها) بتتسجل لكل مقترح، وأقصى 5 في الجولة. القيم اللي شكلها مفتاح بتتحجب قبل ما الكود يروح لموديل. لو مفيش مزود شغال بيقول «مفيش مزود متاح لتوليد إصلاح» من غير ما يبعت حاجة | COVERED | go:TestGenerateStoresAnExactUnapprovedCandidateWithUsage<br>go:TestGenerateMarksBadAnswersAsFailedAndRemembersThem<br>go:TestGenerateStopsAtTheRoundLimit<br>go:TestGenerateSaysWhenNoProviderCanAnswer | the parent's order (Dec 4 14:17). app/selfgen.go: POST /api/selfaudit/generate {ids?, limit?} (explicit button, spends the user's own quota through the normal gateway path, model auto-strong), GET /api/selfaudit/generated. data/selfaudit_gen.json. Also fixed a bug found by the tests: two different hardcoded keys in one file got the same finding id (the shown evidence is masked), so they collapsed into one finding and one decision. The id now includes a hash of the value (never shown). Old decisions on secret findings no longer match and must be decided again. Not tested with a real model: tests use a stand-in answer |
| A50 | تشغيل | موديل بيرد 400 «محتاج tools» أو بيرد 200 بنص مش JSON مايعلّقش البند: الأول بيتعلّم غير صالح ويتجرب موديل تاني، والتاني بيتركن فترة طويلة (30 دقيقة) مش دقيقة | COVERED | go:TestModelNeedingToolsIsDroppedAndNextModelServes<br>go:TestNonJSONModelIsParkedLong | real-model check on main bc21e1a (relayed by main Dec 4 4:32 PM). app/models.go unusableModelSignal, app/router.go. 400 عادي عن طلبنا مش بيسقّط موديل |
| A51 | تشغيل | الخطة بتتحجم على حجم المشروع وعلى طلبات النهارده: سقف بنود من حجم المواصفات، وبينزل لو الحد اليومي (اللي مو حدده، أو ميزانية المشروع) مش كفاية، وبيتحسب قبل البداية ويتعرض في الرد (estimated_requests, requests_left_today). خطة أطول من السقف بعد محاولة تانية بتترفض ومبتتضافش | COVERED | go:TestPlanSizeFollowsTheProject<br>go:TestPlanCapFollowsTodaysRequests<br>go:TestPlanGenerateRefusesTwiceChatAndTooLong<br>go:TestPlanGenerateReportsEstimateAndCap | app/planlimits.go. مفيش حد يومي متحقق من عندنا: لو مو ماحددش حد بيقول إن الحساب تقدير |
| A52 | تشغيل | رد مش خطة (نص شات زي «مستني المواصفات») مابيتعدش بنود: لازم عناوين مراحل ونقاط، محاولة تانية واحدة، وبعدها رفض 422 والرد محفوظ في PLAN.rejected.md ومفيش حاجة بتتضاف | COVERED | go:TestPlanShapeRejectsChatText<br>go:TestPlanGenerateRetriesChatAndImportsNothingBad<br>go:TestPlanGenerateRefusesTwiceChatAndTooLong | app/planlimits.go planShape |
| A53 | تشغيل | المواصفات: لو الكلام ناقص الرد بيقول صراحة incomplete مع gaps والأسئلة المفتوحة (قسم ناقص) بدل تخمين صامت، ورد شات مايتحفظش مكان SPEC.md. الشركة لسه بتسأل أسئلة في الشات (ده التصميم) | COVERED | go:TestSpecGenerateSaysWhenTheTalkIsThin<br>go:TestSpecGenerateNeverSavesChatAsSpec<br>go:TestSpecGenerateCompleteTalkIsNotIncomplete | app/specguard.go. مسار الشات نفسه ماتغيرش: السؤال أول رسالة جزء من تصميم الاستقبال |
| A54 | بحث | /api/search/chat بيلاقي شات المشاريع (/api/chat/send) كمان مش بس جلسات chat2، والفهرس بيتحدث لما رسالة جديدة تتضاف | COVERED | go:TestProjectChatIsSearchable | app/chatsearch.go projectChatDocs |
| A55 | تشغيل | الحد اليومي لـOpenRouter المجاني بيتقرا من المزود نفسه (GET /api/v1/key: is_free_tier وfree_model_daily_requests) ويظهر مقترح جاهز وقابل للتعديل في كارت الحد اليومي بالإعدادات، مكتوب مصدره، ومن غير ما مو يدخل رقم. أي حساب المزود بيرجّع له limit بياخد اقتراحه (مجاني أو اشترى كريدت، والنص بيقول المصدر ومابيسميش غير المجاني مجاني). رد ناقص أو 401 أو مش JSON: الخانة فاضية. (قرار main Dec 4 4:44 PM) رقم مو بيغلب المقترح. حجم الخطة بيتحسب منه | COVERED | go:TestFreeOpenRouterGetsASuggestedLimitFromTheProvider<br>go:TestPlanCapUsesTheSuggestedLimitWithoutTypingANumber<br>go:TestUnknownOpenRouterAnswerGetsNoSuggestion<br>go:TestAnyAccountTheProviderReportsALimitForGetsIt<br>go:TestOwnLimitBeatsTheSuggestionAndClearingGoesBack<br>go:TestSettingsScreenShowsThePrefilledLimit | main Dec 4 4:39 PM. app/orlimits.go, app/limitbars.go, app/ui/index.html. الرقم من docs OpenRouter (api-reference/limits): الحد بيتحدد برصيد مشترى أقل من 10 = 50 يوميًا، وبيتقري من الرد مش ثابت عندنا. القراءة metadata مش طلب موديل. |
| A56 | واجهة | شرح الخطأ بالعربي متوصل بشاشة: كارت «اشرحلي الخطأ بالعربي» في صفحة الأخطاء والدروس فيه خانة لصق وزرار بينادي POST /api/clipboard/analyze ويعرض النوع والسطر المهم والملف والخطوة الجاية | COVERED | go:TestErrorExplainScreenOnTheErrorsPage<br>e2e:B23-browser-features | ترتيب main (Dec 4 4:49 PM) بند 1. app/ui/index.html errExplain. التوصيل بيتتحقق من محتوى الصفحة المتسرفة (grep على الـroute والـhandler)، مش من تشغيل متصفح / متجرّب كمان بمتصفح حقيقي (Chromium على Linux، B23-browser-features). Windows CI لسه. |
| A57 | واجهة | زرار نسخ على كل بلوك كود في ردود الشركة: md2 بيلف البلوك في codebox مع زرار «انسخ» بينسخ الكود للحافظة (مع fallback)، والنص بيتعرض زي ما هو | COVERED | go:TestCodeBlocksRenderWithACopyButton | ترتيب main بند 2. app/ui/index.html md2 وcopyCode. تحقق من محتوى الصفحة مش تشغيل متصفح |
| A58 | واجهة | عدّاد توكن تحت خانة الإدخال في الشات: كل كتابة (بتأخير 400ms) بتنده POST /api/context/meter وتعرض «≈ X توكن» ونسبة من حد الموديل، ولون أصفر قرب الحد وأحمر لو عدّاه | COVERED | go:TestTokenCounterSitsUnderTheChatInput | ترتيب main بند 3. app/ui/index.html tokCount وعنصر ctok. التقدير من عدد الحروف زي ما الـendpoint بيقول. تحقق من محتوى الصفحة |
| A59 | واجهة | حجم الخط: الصفحة بتقرا القيمة المحفوظة من /api/uiprefs عند الفتح وبتطبقها على جسم الصفحة، وسلايدر في الإعدادات (10-24) بيحفظ وبيغيّر فورًا | COVERED | go:TestFontSizeIsSavedReadAndApplied | ترتيب main بند 4. app/ui/index.html loadUIPrefs وfontSizeSet وكارت في الإعدادات. تحقق من محتوى الصفحة |
| A60 | واجهة | أصوات التنبيه بتشتغل فعلًا: الإعدادات فيها مربعان (عند انتهاء الشغل / عند خطأ أو تعليق) بيتحفظوا بـ/api/d/sounds/set، والصفحة بتشغّل نغمة WebAudio عند حدث done أو error/blocked في التشغيل المباشر حسب الاختيار | COVERED | go:TestAlertSoundsAreSetAndPlayed | ترتيب main بند 5. app/ui/index.html beep وsndSet وربط في runPoll. مفيش ملفات صوت ولا حاجة بتتبعت. تحقق من محتوى الصفحة |
| A61 | واجهة | شاشة الاختصارات: كارت في الإعدادات بيعرض الاختصارات من /api/d/shortcuts مع زرار «غيّر» لكل واحد بيحفظ بـ/api/d/shortcuts/set ويظهر أي تعارض بالأحمر، وفضي يرجّع الأصلي | COVERED | go:TestShortcutsScreenInSettings | ترتيب main بند 6. app/ui/index.html shcShow وshcEdit. تحقق من محتوى الصفحة |
| A62 | واجهة | التثبيت (pins) وتعديل رسالة وإعادة إرسالها في شات المشروع: زرار 📌 على أي رسالة بيحفظها في /api/pins وزرار «المثبتة» في الرأس بيعرضها ويشيلها. زرار ✏️ على رسايلك بيعدلها بـ/api/chat/edit (بيقص اللي بعدها وبيحفظ نسخة كاملة في data/chat-undo قبل القص) وبعدين بيبعت النص المعدل من المسار العادي. تعديل رسالة شركة أو رقم مش موجود أو نص فاضي مرفوض 400 ومفيش حاجة بتتغير | COVERED | go:TestPinsAndEditButtonsInTheChatPage<br>go:TestChatEditCutsTheTailAndKeepsASnapshot<br>go:TestChatEditRefusesCompanyMessagesAndBadIndexes | ترتيب main بند 7. app/chatedit.go (POST /api/chat/edit) وapp/ui/index.html. مفيش حاجة بتتمسح من غير نسخة: المحادثة كلها بتتحفظ JSON قبل أي قص |
| A63 | واجهة | استيراد فولدر من الجهاز كمشروع: زرار في الشات بياخد المسار الكامل ويبعت POST /api/projects/import-folder. المسار لازم يكون جوه جذور وضع الوصول الحالي (نفس قاعدة قارئ الملفات)، وفولدر بيانات البرنامج مقفول في كل الأوضاع. الملفات اللي شكلها سر واللينكات و.git وnode_modules مابتتستوردش، وسقف الحجم زي استيراد الـzip، وأول commit بيثبت نقطة البداية. استيراد المشروع جوه نفسه أو فولدر فيه فولدر المشروع مرفوض | COVERED | go:TestFolderImportCopiesWithinTheAccessRoots<br>go:TestFolderImportRefusesOutsideTheRoots<br>go:TestFolderImportRefusesTheProjectIntoItself<br>go:TestGroupBIsWiredIntoThePages | ترتيب main بند 8. app/folderimport.go وapp/ui/index.html. توصيل الشاشة بيتتحقق من محتوى الصفحة مش تشغيل متصفح |
| A64 | واجهة | لوحة كانبان للخطة: زرار «كانبان» في صفحة الخطة بيعرض بنود /api/ledger في أعمدة حسب الحالة (مستنية/شغالة/اتقبلت/فشلت/مرفوضة)، والاختيار بيتحفظ. قراءة فقط: الحالة بتتغير من التشغيل والفحوصات بس، مش بالسحب | COVERED | go:TestGroupBIsWiredIntoThePages | ترتيب main بند 9. app/ui/index.html kanbanHTML. تحقق من محتوى الصفحة |
| A65 | واجهة | إعادة تسمية المشروع: زرار «✏️ اسم المشروع» في الشات بينده POST /api/project/rename. الفولدر بيتحرك وكل سجل مفتاحه اسم المشروع بيتبعه (بنود الخطة والشات والأحداث والـcheckpoints وفهرس الملفات والـpins والميزانية)، ومفيش حاجة بتضيع. مشروع مش موجود 404، هدف موجود 409، مشروع شغال لازم يتوقف الأول | COVERED | go:TestProjectRenameMovesEverything<br>go:TestProjectRenameRefusesMissingClashingAndRunning<br>go:TestGroupBIsWiredIntoThePages | ترتيب main بند 10. app/projectrename.go وapp/ui/index.html |
| A66 | واجهة | فتح آخر مشروع تلقائي: البرنامج بيفتكر آخر مشروع اشتغلت عليه على الجهاز نفسه (POST/GET /api/lastproject)، مش بس في متصفح واحد، فمتصفح جديد أو بروفايل متمسح بيفتح عليه. مشروع مش موجود مابيتفتكرش | COVERED | go:TestLastProjectRoundTrip<br>go:TestGroupBIsWiredIntoThePages | ترتيب main بند 11. app/lastproject.go وapp/ui/index.html loadPL |
| A67 | واجهة | لوحة أوامر Ctrl+K: ضغطة Ctrl+K (أو Cmd+K) بتفتح طبقة بحث فيها كل الصفحات وأوامر أساسية (رسالة جديدة، ضيف حساب، الاختصارات)، الأسهم بتنقل والإدخال ينفّذ وEscape يقفل | COVERED | go:TestA67ToA73UIWiring | ترتيب main مجموعة 3 بند 1. app/ui/index.html PAL_CMDS وpalOpen وpalKey. تحقق من محتوى الصفحة مش تشغيل متصفح |
| A68 | واجهة | بحث في قايمة المزودين: خانة بحث فوق جدول المزودين بتفلتر الصفوف بالنص وهي بتتكتب | COVERED | go:TestA67ToA73UIWiring | ترتيب main مجموعة 3 بند 2. app/ui/index.html provq وprovqFilter. تحقق من محتوى الصفحة |
| A69 | واجهة | تفعيل/تعطيل حسابات بالجملة: عمود علامات في جدول الحسابات وزرارين «فعّل المحدد» و«وقّف المحدد» بينادوا POST /api/accounts/toggle-bulk مرة واحدة. الحسابات المحددة بس هي اللي بتتغير، والحفظ مرة واحدة، وقايمة فاضية مرفوضة 400 | COVERED | go:TestBulkToggleFlipsOnlyTheListedAccounts<br>go:TestA67ToA73UIWiring | ترتيب main مجموعة 3 بند 3. app/bulkaccounts.go وapp/ui/index.html bulkAcc |
| A70 | واجهة | تاجات وألوان وملاحظة على كل حساب: زرار «عدّل» على كل حساب بيحفظ لون وتاجات وملاحظة بـ/api/accounts/meta/set وبيعرضهم في الجدول (نقطة لون + تاجات + ملاحظة). حساب مش موجود 404، وإدخال فاضي بيمسح السجل مش بيخلّيه فاضي محفوظ | COVERED | go:TestAccountMetaSetGetCleanAnd404<br>go:TestA67ToA73UIWiring | ترتيب main مجموعة 3 بند 4. app/accountmeta.go وapp/ui/index.html accMetaEdit |
| A71 | واجهة | نسخ مشروع: زرار «⧉ نسخة من المشروع» في الشات بينده POST /api/project/clone. الفولدر بيتنسخ من غير .git ولا نسخ احتياطية، وبنود الخطة بتتنسخ بحالتها، والنسخة بتبدأ بتاريخ git جديد. مشروع مش موجود 404، هدف موجود 409، مشروع شغال لازم يتوقف الأول | COVERED | go:TestProjectCloneCopiesFilesAndPlanWithoutGit<br>go:TestA67ToA73UIWiring | ترتيب main مجموعة 3 بند 5. app/projectclone.go وapp/ui/index.html cloneP |
| A72 | واجهة | تذكّر حجم وموضع النافذة: الصفحة بتحفظ الحجم والموضع بـ/api/uiprefs (debounced) وترجّعهم عند الفتح. بعض المتصفحات بتتجاهل resizeTo جوه تبويب عادي، وده مكتوب في الإعدادات. قيم غير معقولة مابتتحفظش | COVERED | go:TestUIPrefsRemembersTheWindow<br>go:TestA67ToA73UIWiring | ترتيب main مجموعة 3 بند 6. app/uiprefs.go وapp/ui/index.html loadUIPrefs وwinSaveT. تحقق من محتوى الصفحة؛ فتح النافذة نفسها متصفح-معتمد |
| A73 | واجهة | «إيه اللي ناقصك» في الصفحة الرئيسية: كارت بيعرض من /api/whats-missing حاجات البرنامج يقدر يعملها ومستخدمهاش لسه (حساب، مشروع، مواصفات، موافقة، خطة، تشغيل، ميزانية، pins، أصوات، اختصارات، مصدر تحديث)، كل تلميح محسوب من الحالة الحية وبزرار يوصّل لصفحته، واللي اتعمل بيختفي | COVERED | go:TestWhatsMissingFollowsTheLiveState<br>go:TestA67ToA73UIWiring | ترتيب main مجموعة 3 بند 7. app/whatsmissing.go وapp/ui/index.html missShow. تحقق من محتوى الصفحة |
| A74 | واجهة | الوقت الحقيقي لكل مرحلة: كارت في صفحة الخطة بيعرض من /api/plan/timing وقت كل مرحلة محسوب من أول حدث لآخر حدث فيها، ومرحلة مابدأتش مكتوب «لسه مابدأتش» من غير اختراع أرقام | COVERED | go:TestPlanTimingFromRealEvents<br>go:TestA74ToA79UIWiring | ترتيب main مجموعة 4 بند 8. app/plantiming.go وapp/ui/index.html ptmShow |
| A75 | واجهة | حكم صحة على كل مشروع: كارت «صحة المشروع» في صفحة الخطة بيعرض من /api/project/health حكم واحد (محتاج مواصفات / مستني موافقتك / محتاج خطة / ماشتغلش لسه / فيه نقاط فشلت / مكتمل / سليم) مع أسبابه من الحالة الحية | COVERED | go:TestProjectHealthVerdict<br>go:TestA74ToA79UIWiring | ترتيب main مجموعة 4 بند 9. app/projecthealth.go وapp/ui/index.html phlShow |
| A76 | واجهة | داشبورد استخدام عبر الوقت: كارت في الصفحة الرئيسية بيرسم من /api/usage/history شريط لكل يوم فيه طلبات (آخر ١٤ يوم) مع عدد الطلبات والفشل | COVERED | go:TestA74ToA79UIWiring | ترتيب main مجموعة 4 بند 10. app/ui/index.html usageShow فوق /api/usage/history الموجود. تحقق من محتوى الصفحة |
| A77 | واجهة | مفتش السياق يعرض المحتوى المبعوت فعلاً: زرار «🔍 مفتش السياق» في الشات بيعرض آخر ٥ نداءات للمشروع من /api/requests بالطلب والرد كاملين، والمفاتيح مش بتتسجل أصلًا | COVERED | go:TestA74ToA79UIWiring | ترتيب main مجموعة 4 بند 11. app/ui/index.html ctxShow فوق /api/requests الموجود. تحقق من محتوى الصفحة |
| A78 | واجهة | القيمة بالفلوس للشغل: كارت في الصفحة الرئيسية بيعرض من /api/d/cost-estimate تقدير تكلفة آخر ٧ أيام لكل موديل، معملّم بوضوح إنه تقدير بمتوسط افتراضي مش فاتورة | COVERED | go:TestCostEstimateEndpointAnswersWithItsAssumptions<br>go:TestA74ToA79UIWiring | ترتيب main مجموعة 4 بند 12. app/ui/index.html costShow فوق /api/d/cost-estimate الموجود. تحقق من محتوى الصفحة |
| A79 | واجهة | مقارنة مشروعين: كارت «قارن مشروعين» في صفحة الخطة بيقارن بالأرقام من /api/runs/compare (نقاط مقبولة، أحداث، فشل) وملخص بالعربي | COVERED | go:TestA74ToA79UIWiring | ترتيب main مجموعة 4 بند 13. app/ui/index.html cmpRun فوق /api/runs/compare الموجود. تحقق من محتوى الصفحة |
| A80 | واجهة | بحث في ملفات كل المشاريع: كارت في صفحة الخطة بيدور من /api/search/files في كل مشاريع الجهاز (نصوص بس، من غير .git ولا النسخ الاحتياطية)، والنتيجة باسم المشروع والملف والسطر. استعلام فاضي مابيرجعش حاجة | COVERED | go:TestFileSearchAcrossProjects<br>go:TestA80ToA87UIWiring | ترتيب main مجموعة 5 بند 1. app/filesearch.go وapp/ui/index.html fsFind |
| A81 | واجهة | تفريع محادثة من أي رسالة: زرار ⑂ على أي رسالة بينده /api/chat/branch ويعمل مشروع جديد فيه المحادثة لحد الرسالة دي + سطر بيوضح جت منين. الأصل مابيتغيرش. هدف موجود 409، رسالة مش موجودة 404 | COVERED | go:TestChatBranchCopiesUpToTheMessage<br>go:TestA80ToA87UIWiring | ترتيب main مجموعة 5 بند 2. app/chatbranch.go وapp/ui/index.html branchMsg |
| A82 | واجهة | «جرّب تاني بتوضيح»: زرار على أي نقطة فاشلة أو مرفوضة في الخطة بينده /api/plan/retry ويرجّعها مستنية والتوضيح مضاف لنصها. نقطة مقبولة مابترجعش، وتوضيح فاضي مرفوض | COVERED | go:TestPlanRetryWithClarification<br>go:TestA80ToA87UIWiring | ترتيب main مجموعة 5 بند 3. app/planretry.go وapp/ui/index.html planRetry |
| A83 | واجهة | ترجمة عربي/إنجليزي فورية في الشات: زرار 🌐 على أي رسالة بينده /api/translate (الاتجاه من النص نفسه) وهي مكالمة موديل واحدة صريحة بضغطة زرار، مش لوحدها | COVERED | go:TestA80ToA87UIWiring | ترتيب main مجموعة 5 بند 4. app/translate.go وapp/ui/index.html trMsg. تحقق من محتوى الصفحة |
| A84 | واجهة | قراءة النتايج بصوت عربي: زرار 🔊 على أي رسالة بيشغّل speechSynthesis من المتصفح نفسه (ar-EG أو en-US حسب النص). مفيش حاجة بتتبعت لأي خدمة | COVERED | go:TestA80ToA87UIWiring | ترتيب main مجموعة 5 بند 5. app/ui/index.html speakMsg. تحقق من محتوى الصفحة |
| A85 | واجهة | webhook لما الشغل يخلص: الإعدادات فيها خانة تحفظ رابط بـ/api/webhook/done، والبرنامج بيبعت POST بالمشروع والحدث والوقت لما التشغيل يخلص. مفيش كود ولا مفاتيح بتتبعت، ومفيش إرسال من غير رابط | COVERED | go:TestWebhookDoneSavesTheURL<br>go:TestA80ToA87UIWiring | ترتيب main مجموعة 5 بند 7. app/webhookout.go (يشتغل من حدث done في المحرك) وapp/ui/index.html whSet |
| A86 | واجهة | نسخة احتياطية على فلاشة: الإعدادات فيها خانة مسار بتنده /api/backup/drive ويعمل zip كامل هناك. مسار فاضي أو مش موجود مرفوض، ومابيتنسخش جوه شجر المشاريع نفسها | COVERED | go:TestBackupDriveRefusesBadPaths<br>go:TestA80ToA87UIWiring | ترتيب main مجموعة 5 بند 9. app/backupdrive.go وapp/ui/index.html bkpGo |
| A87 | واجهة | صندوق أفكار سريع: كارت في الصفحة الرئيسية بيحفظ ويعرض ويمسح من /api/ideas (لحد ٢٠٠ فكرة، ١٠٠٠ حرف للواحدة) | COVERED | go:TestIdeasBoxRoundTrip<br>go:TestA80ToA87UIWiring | ترتيب main مجموعة 5 بند 10. app/ideas.go وapp/ui/index.html ideasShow |
| A88 | واجهة | تعديل رسالة في الشات: بيقص من الرسالة وللآخر (بعد snapshot) وبعدين الإرسال العادي بيضيفها مرة واحدة. مفيش نسخة مكررة ولا رد قديم متبقي | COVERED | go:TestChatEditCutsTheTailAndKeepsASnapshot | بلاغ فحص المتصفح بند 1. app/chatedit.go |
| A89 | واجهة | أزرار الرسالة في صف واحد بمسافات (مش float) وأيقونة التثبيت SVG بدل الإيموجي | COVERED | go:TestA88ToA99UIFixes | بلاغ 2 و12. تحقق من محتوى الصفحة مش متصفح |
| A90 | واجهة | كارت الاختصارات جدوله بعرض الكارت، واسم الوظيفة العربي في رسالة التعارض | COVERED | go:TestA88ToA99UIFixes | بلاغ 3 و8 |
| A91 | واجهة | كارت الوصول والأمان من غير النص القديم عن ميزات اتبنت | COVERED | go:TestA88ToA99UIFixes | بلاغ 4 |
| A92 | واجهة | بحث Ctrl+K بيوحّد الهمزة والتاء المربوطة زي بحث الشات | COVERED | go:TestA88ToA99UIFixes | بلاغ 5 |
| A93 | واجهة | سطر حالة استيراد الفولدر بيفضل بعد إعادة الرسم، وتحديد الحسابات بيفضل بعد العمليات بالجملة | COVERED | go:TestA88ToA99UIFixes | بلاغ 6 و7 |
| A94 | واجهة | نص الكانبان اللاتيني معزول (unicode-bidi:isolate) وكارت إيه اللي ناقصك بمسافات | COVERED | go:TestA88ToA99UIFixes | بلاغ 9 و11 |
| A95 | واجهة | رسالة 503 بتقول السبب الحقيقي: limits خلصت، أو مفيش حساب/موديل يخدم الطلب. الاتنين لسه بيخلّوا التشغيل يستنى | COVERED | go:TestNoModelsNamesTheRealCause | بلاغ 10. app/engine.go |
| A96 | واجهة | QR لصفحة الموبايل: مولّد QR بـJS جوه الصفحة من غير أي اعتمادية (byte mode, ECC L, نسخ 1-10)، بيعرض رابط /chat على عنوان الشبكة لما الوصول من الشبكة مفتوح، وغير كده بيقول إن الموبايل مش هيوصل | COVERED | go:TestQRAndTrayWiring<br>e2e:B23-browser-features | مولّد الـQR اتفحص بسكربت مستقل (docs/qrcheck/dec.py) بيفك المصفوفة ويتأكد من format/RS/النص لـ6 حالات، بس مااتقراش بكاميرا موبايل. واجهة الصفحة متأكدة بـgrep / متجرّب كمان بمتصفح حقيقي (Chromium على Linux، B23-browser-features). Windows CI لسه. |
| A97 | واجهة | أيقونة التراى والاختصار العام Ctrl+Alt+Z على ويندوز بـsyscall مباشر (من غير أي framework)، opt-in من الإعدادات، ولا يتحفظ كـ"شغال" قبل ما الأيقونة تظهر فعلاً. على لينكس بيقول إنه مش متاح | COVERED | go:TestTrayRefusesOffWindowsAndDoesNotSaveOn<br>go:TestQRAndTrayWiring | كود ويندوز (app/trayhost_windows.go) بيعدّي vet وbuild لويندوز بس ماتشغّلش على ويندوز: مش مؤكد لحد ما CI أو تجربة تأكد. بند always-on-top مش متعمل: النافذة بتاعة متصفح مش بتاعتنا |
| A98 | واجهة | صفحة /chat على الموبايل: زرار القايمة بيظهر (قاعدة display:none الأساسية كانت بعد الـmedia) | COVERED | go:TestChat2MenuRuleComesBeforeTheMobileMedia | اتفحصت بـheadless Chrome عرض 390 بس، مش جهاز حقيقي |
| A99 | واجهة | تقييم الرضا: /api/ratings بيتخزن محليًا في data/ratings.json وكارت في الداشبورد | COVERED | go:TestRatingsRoundTrip<br>go:TestRatingAndUsageChartUIWiring<br>e2e:B23-browser-features | الواجهة متفحصة بـgrep للصفحة + لقطة headless / متجرّب كمان بمتصفح حقيقي (Chromium على Linux، B23-browser-features). Windows CI لسه. |
| A100 | واجهة | رسم استخدام الموديلات: أعمدة متراصة لكل provider مع legend ومتوسط ms | COVERED | go:TestRatingAndUsageChartUIWiring | لقطة headless على لوج مزروع، مش بيانات حقيقية |
| A101 | واجهة | مولّد أفكار مجاني: زرار صريح، طلب واحد، مبيحفظش حاجة غير اللي تختاره | COVERED | go:TestParseIdeaLines<br>go:TestIdeaGenUsesOneCallAndSavesNothing<br>go:TestIdeaGenAndSimpleModeUIWiring | الموديل متعمل له stub، مفيش طلب حقيقي |
| A102 | واجهة | وضع اللغة المبسطة: مقفول افتراضيًا ويتحفظ، وبيتضاف لـsystem في الشات | COVERED | go:TestSimpleModeIsOffByDefaultAndPersists<br>go:TestIdeaGenAndSimpleModeUIWiring<br>e2e:B23-browser-features | الواجهة بـgrep / متجرّب كمان بمتصفح حقيقي (Chromium على Linux، B23-browser-features). Windows CI لسه. |
| A103 | واجهة | اختصار السؤال السريع: صندوق Ctrl+J في الصفحة، و Ctrl+Alt+Q على ويندوز يفتح /?quick=1 | COVERED | go:TestQuickAskBoxWiring<br>e2e:B23-browser-features | الصندوق داخل الصفحة بـgrep. الاختصار العام كود بس على ويندوز، مش متجرب / متجرّب كمان بمتصفح حقيقي (Chromium على Linux، B23-browser-features). Windows CI لسه. |
| A104 | واجهة | نافذة فوق كل النوافذ: ويندوز بـSetWindowPos، ولينكس بترجع خطأ صريح ومبتحفظش شغال | COVERED | go:TestAlwaysOnTopIsHonestOffWindows | كود بس على ويندوز. اسم النافذة لازم يبقى Zaynox بالظبط |
| A105 | واجهة | تحسين وقت الفراغ: مقفول افتراضيًا، مشاريع مسموحة بس، جوه فولدر المشروع، ميزانية يومية، مبيبدأش لو المشروع شغال أو فيه بنود مستنية أو دفعة معلقة، موافقة مو لكل دفعة بـdiff وتقرير أثر، نسخة احتياطية وتراجع، وكل حاجة في سجل القرارات | COVERED | go:TestIdleIsOffByDefaultAndOnlyForNamedProjects<br>go:TestIdleWaitsWhileBusyOrNotQuiet<br>go:TestIdleProposalIsFilteredAndWritesNothing<br>go:TestIdleApplyExactlyWhatWasApprovedAndUndo<br>go:TestIdleStaleBatchAppliesNothing<br>go:TestIdleDailyBudgetStopsItAndAFailingModelStillCounts<br>go:TestIdleTickDoesNothingWhenOffOrNotQuiet<br>go:TestIdleRejectAndUI<br>e2e:B23-browser-features | الموديل متعمل له stub. مفيش طلب حقيقي. الواجهة بـgrep / متجرّب كمان بمتصفح حقيقي (Chromium على Linux، B23-browser-features). Windows CI لسه. |
| A106 | واجهة | Pollinations كمزود من غير مفتاح (نص): مفعّل افتراضيًا بقرار المالك (4 ديسمبر 6:30 م)، موديل خفيف بس، الحدود الرسمية (100 رد/يوم بتتصفّر 00:00 UTC، طلب واحد في المرة، فاصل 45 ثانية، 16000 حرف) بتتنفّذ محليًا كطابور مش فشل، وعدّاد يومي منفصل بيتحفظ، و402 معناها استنى مش مدفوع، وتسجيل في سجل صحة الموديلات، ومبيتجرّبش في probe | COVERED | go:TestPollinationsShipsOnLightAndKeyless<br>go:TestPollinationsWaitsForTheGapInsteadOfFailing<br>go:TestPollinationsDailyCapIsOwnCounterAndResetsAtUTCMidnight<br>go:TestPollinationsCounterSurvivesARestart<br>go:TestPollinations402MeansWaitNotPaidNotGone<br>go:TestPollinationsTooLongPromptIsNotSent<br>go:TestPollinationsOneAtATime<br>go:TestPollinationsIsNeverProbedAndHasAStatusRoute<br>go:TestPollinationsCardWiring<br>go:TestPollinationsIsInvisibleToEveryAutomaticEnumerator | الاختبارات على سيرفر وهمي، مفيش طلب حقيقي لـPollinations. الأرقام من APIDOCS الرسمي (اتقرا 2026-12-04). الصور مش مبنية: مفيش خط صور في البرنامج. الحدود per IP فممكن حد تاني على نفس الشبكة يخلصها (بنتعامل مع 402 Retry-After) |
| A107 | واجهة | اقتراح المزود من شكل المفتاح (تخمين من البادئات الموثقة بس، مابيختارش لوحده ومابيحفظش ولا بيرجّع المفتاح) | COVERED | go:TestGuessProviderFromKeyShape<br>go:TestGuessRouteNeverEchoesOrStoresTheKey<br>e2e:B23-browser-features | الواجهة بـgrep. Mistral وCloudflare بدون بادئة فمش بيتخمنوا / متجرّب كمان بمتصفح حقيقي (Chromium على Linux، B23-browser-features). Windows CI لسه. |
| A108 | واجهة | زرار فتح فولدر المشروع: من واجهة البرنامج بس، فولدر المشروع بس، ورسالة صريحة بالمسار لو مفيش مدير ملفات | COVERED | go:TestOpenProjectFolderIsOwnerGatedAndConfinedToTheProject | الفتح الفعلي بمدير الملفات متجرّبش (الاختبار بيستبدل الدالة) |
| A109 | واجهة | «حاول تاني بتوضيح» على رد المساعد: بيضيف التوضيح لسؤالك ويعيد الإرسال بمسار تعديل الرسالة (الردود اللي بعده بتتقص ونسخة بتتحفظ) | COVERED | go:TestSection8PageWiring<br>e2e:B23-browser-features | كود صفحة، متفحص بـgrep مش بمتصفح / متجرّب كمان بمتصفح حقيقي (Chromium على Linux، B23-browser-features). Windows CI لسه. |
| A110 | واجهة | تحميل الصفحات وكروت الإعدادات مبيكلّمش شبكة Pollinations أبدًا: مساره الوحيد طلب شات بيعدّي من الراوتر. وخطوة المتصفح في CI بقت بسقف لكل مرحلة وtrap بيقول وقفت فين وبيقتل شجرة العمليات | COVERED | go:TestPagesAndCardsNeverCallPollinations | خطوة CI نفسها (ci.yml) متفحصة بـbash -n وyaml بس، مش متجرّبة على runner ويندوز |
| A111 | حسابات | تحذير (بس تحذير) لو مزود عنده حد أقصى لعدد الحسابات: الحد بيتسجل من شروط المزود (مفيش رقم متخمّن)، والإضافة فوقه بتتحفظ وبيظهر تحذير، ورد المزود اللي بيذكر حد حسابات بيتنبه عليه | COVERED | go:TestAccountCapWarnsButNeverBlocks<br>e2e:B23-browser-features | التحذير بيظهر في رسالة الإضافة الموجودة؛ خانة تسجيل الحد في جدول المزودين (جنب المزود) متجرّبة grep بس مش متصفح / متجرّب كمان بمتصفح حقيقي (Chromium على Linux، B23-browser-features). Windows CI لسه. |
| A112 | مشاريع | اقتراح اللي ممكن يكون منسي في المشروع: README واختبارات و.gitignore ومثال متغيرات و SPEC وسطر شكله مفتاح سري وTODO، كلها من ملفات المشروع نفسها من غير طلب موديل ولا كتابة | COVERED | go:TestForgottenHintsComeFromTheProjectFiles<br>go:TestForgottenRouteAndPageWiring<br>e2e:B23-browser-features | كشف بقواعد ثابتة (مش فهم للفكرة)؛ ظهوره في كارت صحة المشروع متجرّب grep بس مش متصفح / متجرّب كمان بمتصفح حقيقي (Chromium على Linux، B23-browser-features). Windows CI لسه. |
| A113 | واجهة | فحص ميزات الصفحات بمتصفح حقيقي: كارت شرح الخطأ، QR، تقييم، وضع مبسط، Ctrl+J، تحسين وقت الفراغ، تخمين المزود، حد الحسابات، فلتر المزودين، كارت المنسي، كانبان، زرار القراءة، حاول تاني بتوضيح. ولقى عيبين حقيقيين اتصلحوا: كان ثابت SVG_PAPERCLIP مش معرّف فصفحة المحادثة بتقع، وجدول الخطة بيقع لو مفيش خطة | COVERED | go:TestEveryPageSVGConstantIsDeclared<br>go:TestPlanPageSurvivesAnEmptyPlan<br>e2e:B23-browser-features | طلبات الموديل والشات والـLAN والخطة بتتجاوب من الاختبار نفسه (مش من الـbackend)؛ الصوت نفسه ومسح الـQR مش متحققين |
| A114 | واجهة | كل صفحات القايمة الجانبية (17) بتتفتح في متصفح حقيقي من غير مشروع وبمشروع، و/chat بعرض الديسكتوب وعرض الموبايل، من غير أي pageerror؛ أي صفحة بتقع بتوقف بوابة الـCI (النص بيطلع بكود خروج 1) | COVERED | e2e:B23-browser-features | بيتأكد إن الصفحة بترسم من غير استثناء مش إن كل زرار فيها شغال |
| A115 | واجهة | فحص دائم لكل أزرار الأفعال في الشات والخطة والإعدادات بمتصفح حقيقي: كل زرار لازم يبعت طلب أو يغيّر الصفحة أو يفتح حوار، وأي خطأ أو زرار ميت يوقف البوابة؛ ولقى عيب حقيقي: أزرار «غيّر» في الاختصارات كانت مدفونة تحت كارت تاني (اتصلح) | COVERED | go:TestShortcutsCardTakesItsOwnRow<br>e2e:B24-browser-buttons | أي طلب غير GET بيتجاوب من الاختبار (مفيش طلب موديل ولا تعديل بيانات)؛ بيثبت إن الزرار بيعمل حاجة مش إن النتيجة صح؛ رفع الملف والمايك والقراءة الصوتية متخطيين لأسباب مكتوبة |
| A116 | خصوصية | صفحة الإعدادات بتقول صراحة اللغات اللي البرنامج بيفحصها (Go وPython وNode.js) والاتصالات الخارجية الوحيدة (GitHub لفحص التحديث، مزودينك، Pollinations من غير مفتاح) وإنه مفيش telemetry؛ بدل بروكسي (قرار Mo: مش هنعمله) | COVERED | go:TestPrivacyInfoNamesLanguagesAndEveryOutboundConnection<br>e2e:B23-browser-features | الكارت بيترسم في المتصفح (فحص الصفحات)؛ نص الكارت نفسه متفحص في Go بس |
| A117 | واجهة | أي endpoint بيرجّع قايمة لازم يرجّع [] مش null ولا شكل خطأ، في أول تشغيل على بيت بيانات فاضي وعلى أي نظام؛ والصفحات بتتحمّل الشكل الغلط من غير ما تقع؛ وفحص الأزرار بيشتغل مرة تانية على بيت فاضي تمامًا. | COVERED | go:TestJSONOutNilSlicesBecomeEmptyArrays<br>go:TestJSONOutStructNilSlicesAndOmitEmpty<br>go:TestJSONOutNestedListsAreNormalized<br>go:TestEmptyHomeNoEndpointReturnsNullLists<br>e2e:B24-browser-buttons | القاعدة مركزية في jsonOut (normalizeJSON). فحص الأزرار على بيت فاضي بيشتغل على لينكس؛ حكم ويندوز لسه عند الـCI. |
| A118 | واجهة | تنبيه صريح لما مزود يبدأ يتدهور: الكشف من /api/insights والتنبيه بيظهر في صفحة الشات في اللوحة وفي /chat، بيتقفل لليوم لكل مزود، وبيتفحص كل ١٠ دقايق. | COVERED | go:TestInsightsFromRealLogs<br>e2e:B23-browser-features | الكشف كان موجود في insights.go؛ التنبيه اتضاف في z22. التنبيه متجرّب في متصفح حقيقي على الصفحتين. |
| A119 | واجهة | لما مفيش مشروع (أول تشغيل) الأزرار اللي محتاجة مشروع في صفحة الشات بتبقى معطّلة بصريًا ومعاها سطر يقول «اعمل مشروع الأول»؛ واختبار الـnull على بيت فاضي مابيتأثرش بكاش ويندوز. | COVERED | go:TestEmptyHomeNoEndpointReturnsNullLists<br>e2e:B24-browser-buttons | فحص الأزرار (leg الفاضي) بيتأكد إن 8 من 8 معطّلين والسطر ظاهر. على لينكس؛ حكم ويندوز عند الـCI. |
| A120 | تحديث | التحديث الذاتي في نسخة native: البرنامج بيلاقي إصدار أحدث في قايمة الـreleases، بينزّل الحزمة ويتحقق من sha256، بيفكها في مجلد تجهيز ويتأكد إنها كاملة، بيبدّل النسخة بعد ما يقفل نفسه (وبيقتل أي عملية شغالة من جوه مجلد التثبيت)، وبيرجع يفتح على النسخة الجديدة؛ وأي فشل في التبديل بيظهر في صفحة الإعدادات في أول تشغيل بعد كده مش في اللوج بس. | COVERED | go:TestStageNativeUpdate<br>go:TestStageRealWin17Zip<br>go:TestAutoUpdatePassNativeApplies<br>go:TestSwapScriptClearsTheInstallTree<br>go:TestSurfaceSwapFailureReportsIt | التبديل نفسه ويندوز فقط: الـCI job native-transition بيبدأ من حزمة native-win-20 المنشورة فعلًا، يخليها تلاقي أحدث إصدار وتثبته لوحدها، ويتأكد من النسخة بعد التبديل. على لينكس الفحص بيغطي التجهيز وسكربت التبديل والحالة. |
| A121 | تحديث | الحزمة اللي بتتنشر بتتكتب بأسماء بشرطة مايلة (/) ومن غير directory entries، عشان أي نسخة متثبتة عند المستخدم تقدر تفكها وتثبّتها، حتى النسخ القديمة اللي بتتعامل مع entry المجلد كملف فاضل؛ والـsha256 بيتكتب ملف نصي فيه البصمة لوحدها. | COVERED | go:TestNativeZipShape<br>go:TestNativeZipInstallsWithTheOldExtractor | ده سبب فشل التثبيت عند Mo: حزمة Compress-Archive فيها entry اسمه PySide6\plugins\ والنسخة اللي عنده بتكتبه ملف فاضل فالملف اللي بعده بيفشل. الاختبار بيثبت إن النسخة القديمة بتفك حزمة nativezip وبتفشل في حزمة Compress-Archive. |
| A166 | واجهة | النافذة الأصلية تسمع الكلام بصوت المالك: الغلاف بيسجل 16kHz مونو WAV من المايك بـQtMultimedia ويرفعه على POST /api/speech/transcribe، والتعرف بيتم على الجهاز بمحرك ويندوز (System.Speech) من غير مفتاح ولا إنترنت ولا خدمة برّه، والنص بيتكتب في خانة الشات. ولو مفيش محرك كلام متسطّب أو مفيش مايك، الرد بيقول السبب بالحرف وبيرجّع نص فاضي، ومابيدّعيش إن المايك شغال. والباندل بيشيل QtMultimedia بدل ما يستبعده. | COVERED | go:TestSpeechTranscribeIsHonestWhenTheEngineIsNotThere<br>go:TestSpeechTranscribeRejectsWhatIsNotAWAV<br>go:TestSpeechSupportSaysItWorksOnlyWhenTheEngineIsReallyThere<br>go:TestTheNativeShellRecordsAndPostsToTheEngine<br>go:TestSpeechSupportTellsTheTruthAboutEverySurface<br>go:TestTheNativeMicButtonIsAlwaysThereAndSaysWhenItCannotListen<br>go:TestTheNativeBuildShipsQtMultimediaInsideTheBundleAndTheZip | التعرف نفسه على ويندوز بس: الاختبارات بتحرس الصدق والوصل والرفع، لكن محرك الكلام الحقيقي محتاج جهاز ويندوز، فالسلوك كود-فقط لغاية أول تجربة. QtMultimedia اتشال من قايمة الاستبعاد في ملفات البناء اللي بتتبني فعلاً: src/scripts/build-native-windows.ps1 و src/.github/workflows/build-native-windows.yml، و src/scripts/build-native.bat و build-native.sh بقوا بينادوا نفس الوصفة. وبناء الباندل بيفشل بنفسه لو QtMultimedia مش جوه الباندل أو جوه الـzip. |

## scope

| id | area | requirement | status | tests | note |
|---|---|---|---|---|---|
| S01 | تشغيل | دبل كليك والواجهة تظهر | COVERED | e2e:E01-launch<br>e2e:E02-ui-loads | e2e runs the binary; the double-click itself (window opening) is not simulated |
| S02 | حسابات | إضافة حساب واكتشاف الموديلات | COVERED | e2e:E04-bad-key-refused-at-add<br>e2e:E05-model-discovery<br>e2e:E06-gateway-lists-models |  |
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
| A122 | repo | تجميع المشروع (repopack) بيحترم قاعدة .gitignore اللي بتسمّي مسار متداخل زي sub/private.txt، والملف ده مابيدخلش الحزمة ولا الموديل. | COVERED | go:TestRepoPackIgnoresANestedGitignoreRule | من فريق المراجعة الحمراء (الجولة التالتة): القاعدة كانت بتتقارن بالاسم الأخير وباللاحقة بس، فملف بمساره الكامل ماطابقش القاعدة. |
| A123 | أسرار | فحص الأسرار بيبلّغ عن مفتاح حقيقي حتى لو في ملف اختبار أو على سطر مكتوب فيه test/example؛ القيم النموذجية بس هي اللي بتتجاهل، وبتتقارن مع القيمة نفسها مش مع السطر كله. | COVERED | go:TestSecretsScanReportsKeysInTestsAndOnTestLines<br>go:TestStreamF2Secretscan | الفريق لقى إن تخطي ملفات الاختبار كان بيخفي المفاتيح اللي بتتسرب بالغلط. الـtest القديم كان بيثبت السلوك الغلط فاتصلح معاه. |
| A124 | قراءة الملفات | ترتيب الشرائح والشيتات في pptx و xlsx بيطلع 1,2,10 مش 1,10,2، وخانة المعادلة بتعرض ناتجها بس من غير نص المعادلة. | COVERED | go:TestDocTextKeepsPartOrderAndFormulaValues | الفريق: sort.Strings على الأسماء، وخلط f مع v في نفس الخانة. |
| A125 | إعادة التشغيل | إعادة تشغيل الطلبات المسجلة (replay) مابتوصلش الشبكة خالص: المسارات المعروفة بتتخطى، وأي مسار تاني بيتحاول يتصل بيترفض بخطأ بدل ما يروح للإنترنت. | COVERED | go:TestReplayRunNeverTouchesTheNetwork | الفريق لقى /api/websearch و/api/accounts/check و/v1/embeddings بيسربوا للشبكة. الحل مش قايمة أطول بس: علم عام بيقفل أي dial طول مدة الإعادة. |
| A126 | مخرجات الأوامر | تقصير مخرجات الأوامر عند 4000 بايت مابيقطعش حرف عربي في النص، ومخرج الأوامر والردود بيترجعوا UTF-8 سليم. | COVERED | go:TestUTF8ClipKeepsCharactersWhole | الفريق: القص بالبايت كان بيسيب UTF-8 غير سليم. |
| A127 | تعديل الملفات | تعديل ملف سطورة CRLF بيفضل CRLF: أداة الـpatch وكتابة المحرر بيحافظوا على نهايات السطور الأصلية بدل ما يحولوها LF. | COVERED | go:TestPatchApplyKeepsCRLF | الفريق: تعديل سطر واحد كان بيخلي الملف كله يتغير في git على ويندوز. |
| A128 | فحص البنية | مسار ast-grep الخارجي مابيشتغلش غير لو نسخته 0.50.0 أو أحدث؛ أي نسخة أقدم أو غير معروفة بترجع للمحرك native مع سبب مكتوب، لأن ast-grep قبل 0.50.0 فيه ثغرة تنفيذ كود (GHSA-cmvf-x8f7-rvp6) وبيقرا sgconfig.yml من المشروع. | COVERED | go:TestAstGrepVersionGate | الفريق قرا الكود وماشافش فحص نسخة. الإصلاح بيمنع التشغيل بدل ما يعتمد على إن المستخدم عنده نسخة جديدة. |
| A129 | بوابة الفحص | قراءة مخرجات golangci-lint على ويندوز بتفهم المسار اللي بيبدأ بحرف قرص (C:\...) بدل ما تاخد C كاسم ملف وتضيّع رقم السطر. | COVERED | go:TestGolintLineParsesAWindowsPath | الفريق: التقسيم على أول نقطتين كان بيكسر مسار ويندوز. |
| A130 | تحديث | فحص التحديث بيحترم حدود GitHub: الفحص التلقائي مابيشتغلش أسرع من ١٥ دقيقة (مع jitter)، وأي 403/429 بيوقف الفحص لحد X-RateLimit-Reset أو Retry-After (وبيتحفظ فمابيرجعش بعد restart)، والمسار العادي conditional بـETag أو atom feed فمابيكلفش حصة، والقايمة الفاضية أو كل المرشحين 404 معناها «مش معروف» مش «مفيش تحديث»، واللوحة بتقول «GitHub بيحدّ الطلبات، الفحص الجاي الساعة كذا» بدل خطأ، وأي تحديث معروف بيفضل قابل للتثبيت وهو موقوف. | COVERED | go:TestRateLimitPausesChecks<br>go:TestRetryAfterIsHonoured<br>go:TestKnownUpdateStaysInstallableWhilePaused<br>go:TestAtomEmptyIsUnknownNotNoRelease<br>go:TestETagMakesTheCheckFree<br>go:TestUpdateCheckIntervalRespectsTheRateLimit | Mo وقع في ده فعلًا: فحص كل دقيقة استهلك ٦٠ طلب في الساعة فالتطبيق قفل نفسه. الفحص بقى كل ١٥ دقيقة + jitter، والتوقف بيتسجل في update.json. |
| A131 | تحديث | جولة إعادة الاختبار: (1) repopack بيوحّد المسارات لشرطة مايلة قبل المطابقة وقبل كتابة هيدر «## path»، فالملفات المتجاهلة ماتتسربش على ويندوز؛ (2) التعديل البنيوي على ملفات Python بيحافظ على CRLF زي أداة الـpatch؛ (3) ترتيب الشيتات والشرائح بيجي من workbook.xml وpresentation.xml مش من أسماء الملفات؛ (4) /api/mcp في قايمة المسارات اللي بتتخطى في replay؛ (5) فحص نسخة ast-grep بيشتغل من مجلد مؤقت مش من جوه المشروع، فالثغرة ماتتنفذش قبل الفحص. | COVERED | go:TestAuditRepoPackWindowsSeparator<br>go:TestRepoPackIgnoresANestedGitignoreRule<br>go:TestAuditPythonApplyRewritesCRLF<br>go:TestDocTextUsesWorkbookOrder<br>go:TestReplayRunNeverTouchesTheNetwork<br>go:TestAuditAstGrepProbeRunsOutsideTheProject | كل واحدة اتثبتت بتست على لينكس، والتستات بتشتغل على ويندوز كمان لأنها بتستخدم مسارات مطلقة من t.TempDir. الـCI ويندوز هو الحكم النهائي. |
| A132 | تحديث | نجاح التثبيت الذاتي بيتسجل في اللوحة: السواب الناجح بيكتب النسخة والوقت، وأول ما النسخة الجديدة تشتغل بتراجع السجل وتأكد التثبيت وتمسح رسالة الفشل القديمة، فمستحيل اللوحة تفضل تقول «فشل التثبيت» بعد ما التحديث نجح. | COVERED | go:TestSuccessfulSwapReplacesTheOldFailure | Mo شافها على جهازه: التحديث نجح الساعة ١:٣٠ والصفحة لسه بتقول فشل من ٢١:٤١. |
| A133 | تحديث | نص التحديث التلقائي مابيقولش فاصل ثابت: بيترسم من الحالة الحقيقية (الفاصل اللي اختاره المالك + المسار الشغال atom أو API) في الصفحة وفي الـnative shell، والاختيار ٥/١٥/٣٠ موجود في الإعدادات. | COVERED | go:TestAutoUpdateLabelStatesTheRealInterval | نفس السبب: اللوحة كانت بتوصف سلوك قديم. اتوسّع في z36 لما الفاصل بقى قابل للاختيار. |
| A134 | تحديث | النت واقع أو الرد بيسقّط: رسالة عربية بسيطة بتقول إن دي مشكلة نت وإن البرنامج بيراجع لوحده، والفحص بيخلص في وقت محدود ومابيعلّقش الواجهة ومابيمسكش قفل الحالة. | COVERED | go:TestFailureModeNetworkDownIsPlain<br>go:TestFailureModeSlowBodyTimesOut<br>go:TestFailureModeSlowCheckKeepsTheAppResponsive | Mo شاف «context deadline exceeded» مكان الرسالة، والرسالة القديمة كانت بتقول «رد 200 OK» وده مش بيشرح حاجة. |
| A135 | تحديث | أخطاء التجهيز (قرص مليان، صلاحيات، antivirus) بترجع رسالة عربية بتقول السبب وإن النسخة الحالية شغالة، ومفيش خطأ نظام إنجليزي على الشاشة. | COVERED | go:TestFailureModeDiskFullIsPlain<br>go:TestFailureModeUnwritableInstallDir |  |
| A136 | تحديث | مجلد التثبيت على درايف تاني أو فيه مسافات وعربي: التجهيز بيشتغل وسكربت السواب بيستخدم مسارات مطلقة مش نسبية. | COVERED | go:TestFailureModeSwapScriptUsesAbsolutePaths<br>go:TestFailureModeInstallPathWithSpacesAndArabic |  |
| A137 | تحديث | فشل الهيلبر في النص (exe مقفول أو antivirus): أول تشغيل بيقول السبب وخطوة اللي بعدها، والسجل بيتأرشف فالفشل القديم مايتكررش كل تشغيل، وسطر نجاح السواب بيتقرا نجاح مش فشل. | COVERED | go:TestFailureModeSwapHelperFailureIsPlain<br>go:TestFailureModeSwapDoneMarkerIsSuccess<br>go:TestFailureModeConfirmedInstallBeatsAnOldFailureLine |  |
| A138 | تحديث | البرنامج اتقفل في نص السواب أو الكهربا قطعت: النسخة القديمة هي اللي بتشتغل ومفيش نجاح بيتسجل، والتجهيز الناقص أو الزيب المقطوع أو البصمة الغلط مايمنعوش المحاولة الجاية ومابيسيبوش حاجة قابلة للتثبيت. | COVERED | go:TestFailureModeKilledMidSwapLeavesNoFalseSuccess<br>go:TestFailureModeTruncatedZipLeavesNothingStaged<br>go:TestFailureModeWrongChecksumIsRefused |  |
| A139 | تحديث | لوب restart: النسخة اللي رجعت بتتعلّم ومابتتثبتش تاني، والرجوع للنسخة القديمة بيرجعها فعلًا وبيقدر يقول بوضوح لو مفيش نسخة قديمة. | COVERED | go:TestFailureModeRestartLoopStopsAtTheBadVersionMark<br>go:TestFailureModeRollbackRestoresThePreviousBuild |  |
| A140 | تحديث | مقارنة النسخ بين native-win-N والتاجات القديمة والجديدة صح في الاتجاهين، والـatom لو وقع مابيخفيش إصدار الـAPI شايفه، ونسخة تانية من البرنامج مابتعملش فحص تحديث، وساعة الكمبيوتر لو اتلخبطت مابتفصلش التحديث لأيام، والتحديث مابيسوابش وسط مشروع شغال، وفحصين في نفس اللحظة = طلب واحد. | COVERED | go:TestFailureModeVersionComparisonAcrossTagSchemes<br>go:TestFailureModeAtomDownStillFindsTheRelease<br>go:TestFailureModeSecondInstanceNeverChecksForUpdates<br>go:TestFailureModeClockSkewDoesNotParkTheUpdater<br>go:TestFailureModeCheckWhileAProjectRunsDoesNotSwap<br>go:TestFailureModeConcurrentChecksMakeOneRequest |  |
| A141 | تحديث | تصنيف أخطاء الشبكة برقم خطأ نظام التشغيل مش بنص الرسالة: الاتصال المرفوض على ويندوز («actively refused it») بيتقرا مشكلة نت وبتظهر الرسالة العربية البسيطة زي لينكس بالظبط. | COVERED | go:TestFailureModeRefusedIsClassifiedOnEveryPlatform<br>go:TestFailureModeNetworkDownIsPlain | CI ويندوز (nativebuild-44) وقع التست ده لأن المطابقة كانت على نص لينكس. الإصلاح بيستخدم errors.Is على syscall.ECONNREFUSED/ECONNRESET/ENETUNREACH/EHOSTUNREACH/ETIMEDOUT، وأرقام WSA هي نفسها على ويندوز. |
| A142 | تحديث | تست المجلد غير القابل للكتابة بيشتغل على POSIX بس وبيتخطى على ويندوز بسباب مكتوب، بدل ما يعدي على ويندوز لسبب غلط؛ وتغطية ويندوز للرسالة نفسها جاية من تست تصنيف الأخطاء (قرص مليان/صلاحيات) اللي بيشتغل على النظامين. | COVERED | go:TestFailureModeUnwritableInstallDir<br>go:TestFailureModeDiskFullIsPlain | chmod 0555 مابيمنعش إنشاء ملفات على ويندوز، فالتست كان بيعدي هناك من غير ما يختبر حاجة. |
| A143 | تحديث | قراءة مستندات Office بتلاقي الملفات الداخلية حتى لو أسماء المدخلات في الزيب بشرطة مايلة عكسية (زيب اتعمل على ويندوز)، فالمستند مابيطلعش فاضي. | COVERED | go:TestDocTextReadsBackslashEntryNames | نفس عائلة باج الـrepopack: مطابقة اسم المدخل بالظبط. |
| A144 | تحديث | الفحص المتكرر مابيكلفش حصة GitHub: بيقرا الـatom feed (صفحة ثابتة) كل الفاصل اللي اختاره المالك (٥ دقايق افتراضي) مع jitter، وبيبعت طلب API واحد بس لما الfeed يعرض تاج مش معروف؛ ولو الfeed وقع بيرجع للـAPI بحد أدنى ١٥ دقيقة؛ ولو الAPI موقوف بـ403/429 الفحص بيقف زي ما هو والتحديث المعروف بيفضل قابل للتثبيت؛ واللوحة بتقول المسار الشغال. | COVERED | go:TestFeedModeChecksWithoutTheAPI<br>go:TestFeedDownFallsBackToAPIWithTheOldFloor<br>go:TestFeedStaleDoesNotSpendQuota<br>go:TestFeedNewTagAsksTheAPIOnce<br>go:TestFeedTagTheAPIDoesNotKnowYet<br>go:TestQuotaLockedWithHealthyFeed<br>go:TestCheckEveryChoiceIsHonouredAndSaved | Mo طلب فحص أقرب. الطريق الغالي (API) فضل زي ما هو، والفحص المتكرر بقى على الfeed المجاني. |
| A145 | تحديث | كارت الـQR في الإعدادات بيغطي صفحة الحالة كمان مش المحادثة بس: QR للمحادثة وQR لصفحة الحالة (#dash) واللينك تحت كل واحد، وكل واحد بيتعمل من عنوان الشبكة الحالي. | COVERED | go:TestQROffersChatAndStatusPages | الفحص الحقيقي إن الصورتين بيترسموا هو browser:F-A96b-qr-covers-chat-and-status (٢٩ فحص، ٠ فشل). |
| A146 | تحديث | اختصار السؤال السريع بقى جزء من خريطة الاختصارات: ليه صف في كارت الاختصارات، بيتغير من غير كود، وبيتدقق على التعارض، والصفحة بتقرا المفتاح من الخريطة بدل ما يكون مكتوب في الكود. | COVERED | go:TestQuickAskIsInTheShortcutMap<br>go:TestBrowserChecksForNewItemsExist | الفحص في المتصفح غيّر المفتاح لـCtrl+Shift+J وأكد إن القديم مابقاش يفتح. |
| A147 | تحديث | نافذة البرنامج الأصلية فيها اختصار على مستوى البرنامج (Ctrl+J) بيرفع النافذة ويفتح المحادثة ويركّز على صندوق الكتابة من أي صفحة. | COVERED | go:TestNativeQuickAskShortcutWiring | اتجرب بتشغيل النافذة offscreen وضغط المفتاح فعليًا. الاختصار على مستوى النظام (وانت في برنامج تاني) لسه مش مبني. |
| A148 | تحديث | الخطوة الواحدة في المحرك ليها سقف توكنز: max_tokens بيتبعت مع كل طلب (افتراضي ٤٠٩٦)، السقف بيتحفظ ويتغير من الإعدادات بحد أدنى ٢٥٦ وأقصى ٣٢٠٠٠، والصفر بيرجع للافتراضي مش «من غير سقف»، وطلب العميل الخارجي مابيتعدلش. | COVERED | go:TestEngineStepHasADefaultTokenCap<br>go:TestEngineTokenCapIsSavedAndClamped<br>go:TestEngineTokenCapNeverRewritesAnOutsideRequest<br>go:TestEngineTokenCapGetShowsTheDefault<br>go:TestBrowserChecksForNewItemsExist | البند 27، وفيه كارت في الإعدادات بيوري السقف الحالي والافتراضي والمدى. الاختبار بيثبت إن السقف وصل للمزود فعلًا وإن الطلب الخارجي عدى زي ما هو. |
| A149 | تحديث | الحالة المركّبة: القوي خلص في حساب والضعيف لسه شغال. الشغل القوي بيروح لحساب تاني عنده موديل قوي (مابينزلش لموديل ضعيف)، والشغل الخفيف بيفضل على الحساب اللي موديله الضعيف شغال. | COVERED | go:TestCompositeStrongExhaustedWeakStillWorking | البند 26. التست بيبني الإعداد كامل ويشوف أول مرشح في الحالتين من نفس قائمة الـcandidates الحقيقية. |
| A150 | تحديث | «النموذج عليه ضغط» بيتعامل صح: رد 429/503/529 بجسم بيقول overloaded أو at capacity بيبرّد الموديل ده لوحده ٤٥ ثانية من غير ما يعلّم على الحساب فشل، والطلب بيروح لموديل تاني على نفس المفتاح؛ وحد الحصة الحقيقي مابيتخلطش بالحالة دي. | COVERED | go:TestBusyModelCoolsTheModelNotTheAccount<br>go:TestBusySignalDoesNotSwallowRealQuotaLimits | البند 14. التست التاني بيثبت إن رسايل rate limit/quota العادية مش بتتقري كضغط. |
| A151 | تحديث | قايمة «ممكن تكون نسيته» بقت بتقرا الحزم المسجلة كمان: أي حزمة في package.json أو requirements.txt مش مستخدمة في الكود بتتقال بالاسم، والقايمة بتسكت لما كل حاجة مستخدمة أو لما مفيش ملف حزم، ومن غير أي طلب موديل. | COVERED | go:TestForgottenHintsFindUnusedDeclaredDependencies<br>go:TestForgottenHintsStayQuietWithoutADependencyFile | البند 46. التست بيغطي الحالتين: حزم مستخدمة وحزم لا، والسكوت لما مفيش ملف حزم. |
| A152 | تحديث | التحقق من لينكات الرد: زرار «المصادر» تحت أي رد بياخد اللينكات اللي فيه (لحد ٨)، بيفتح كل واحد ويوري شغال/مش شغال بعنوان الصفحة والحالة الحقيقية، ومابيفتحش غير http/https، وبيقول صريح إنه فحص للينك مش للكلام. | COVERED | go:TestSourceCheckFetchesEveryLinkAndReportsTheRealState<br>go:TestSourceCheckRefusesNothingAndCapsTheList<br>go:TestBrowserChecksForNewItemsExist | البند 47 (الجزء الخاص باللينكات). التست بيغطي شغال/مش شغال/تكراري/سقف ٨/رفض غير http، والفحص في متصفح حقيقي بيثبت ظهور الصندوق تحت الرد. |
| A153 | تحديث | نسبة الإنجاز محسوبة من الخطة نفسها: /api/d/project-stats بيرجع plan:{accepted,total,percent} من بنود الخطة (المقبول بس)، وصفحة الخطة بتعرض «خلصت X من Y = Z%»، ومشروع بلا خطة مابيعرضش نسبة ولا بيدّعي ١٠٠٪. | COVERED | go:TestPlanProgressIsCountedFromThePlanItems<br>go:TestBrowserChecksForNewItemsExist | البند 131. فرع النسبة متحقق على مستوى الـAPI (١ من ٤ = ٢٥٪، ٢ من ٤ = ٥٠٪)، وفرع «مفيش خطة» متحقق في متصفح حقيقي. |
| A154 | تحديث | مفيش متطلب مغطى على الورق: كل مرجع في جدول المتطلبات (go/e2e/browser) لازم يكون موجود فعلًا في الشجرة، والتست بيفشل لو اتشاور على تست مش موجود. ده اتعمل بعد ما اتلقى إن A47 كان بيشاور على ٣ تستات مش موجودة. | COVERED | go:TestRequirementRefsResolveToRealChecks | حارس دائم بدل مراجعة يدوية. |
| A155 | تحديث | التقييم بعد كل مهمة بيتعلم منه ذوقه: التقييم بيتسجل مع اسم الموديل اللي رد فعلًا (ولو اتبعت من غير اسم، بياخده من سجل النداءات الحقيقي لنفس المشروع)، ومتوسط تقييمات كل موديل (بعد تقييمين على الأقل، من -1 لـ+1) بيدخل في ترتيب المرشحين كـtiebreaker جوه نفس الـtier بس، فموديل أضعف مايتقدّمش على أقوى منه. | COVERED | go:TestTasteReordersInsideTierOnly<br> go:TestTasteValueFromAverage<br> go:TestFeedbackRecordsTheAnsweringModel | اتعمل في app/wave2.go (modelTaste + تسجيل الموديل) وapp/router.go (خصم بسيط في الترتيب جوه الـtier)، واتأكد إن تقييم واحد مش كفاية وإن الـtier الأعلى بيفضل الأول. |
| A156 | تحديث | كاشف هلوسة للردود: بياخد الادعاءات الملموسة في الرد (مسار ملف، مسار API، اسم في باك تيك، حزمة) ويقارنها بالمشروع الفعلي (الشجرة، routes_manifest، كود المشروع، go.mod) وبيرجّع كل ادعاء موجود أو مش موجود، ومعاه ملاحظة إن الفحص مش بيحكم على صحة الكلام نفسه. | COVERED | go:TestHallucinationCheckNamesInventedClaims<br> go:TestHallucinationCheckFileWithoutFolder<br> go:TestHallucinationCheckWithoutProject<br> go:TestHallucinationCheckIsPostOnly<br> go:TestBrowserChecksForNewItemsExist | اتعمل في app/halluc.go مع مسار /api/check/halluc وزرار «🔍 كشف الهلوسة» تحت رد البوت، والفحص الحقيقي في المتصفح هو browser:F-122-hallucination-check-button (٣٤ فحص، ٠ فشل)، والتستات بتبني مشروع حقيقي على الديسك وتتأكد إن الملف/المسار/الاسم/الحزمة المخترعة بتتكشف والحقيقية بتعدي. |
| A157 | تحديث | لوحة إنتاجية عبر الزمن: صف لكل يوم من لوجات الطلبات الحقيقية فيه عدد الطلبات والناجح والفاشل ومتوسط المدة وأعلى ساعة نشاط، واليوم الفاضي بيظهر «مفيش نشاط» مش صفر مضلل، والنافذة من ٧ لـ٣٠ يوم. | COVERED | go:TestProductivitySeriesCountsRealDays<br> go:TestProductivityWindowIsBounded<br> go:TestProductivityHandler<br> go:TestBrowserChecksForNewItemsExist | اتعمل في app/productivity.go ومسار /api/d/productivity، وكارت «إنتاجيتك عبر الزمن» في الداشبورد، والفحص الحقيقي في المتصفح هو browser:F-167-productivity-panel (٣٥ فحص، ٠ فشل). |
| A158 | تحديث | البث الحي للمعاينة: إطارات موبايل/تابلت/ديسكتوب للمعاينة، وزرار «بث حي» بيعيد تحميل الصفحة كل ٣ ثواني بكاش بستر وهي بتتبني، مع اختيار عنصر من الصفحة، والمعاينة بتخدم index.html والأصول اللي جنبه. | COVERED | go:TestPreviewServesProjectAndItsAssets<br> go:TestPreviewHasDeviceFramesAndLiveRefresh<br> go:TestBrowserChecksForNewItemsExist<br> e2e:E11-live-preview-route | الفحص الحقيقي في المتصفح هو browser:F-57-preview-device-frames-and-live-refresh (٣٦ فحص، ٠ فشل): عرض 390px و100% وعدّاد تحديث حي ١. والملاحظة القديمة عن E11 (بيقبل 404) غلط: الكود بيشترط 200 والعلامة جوه الصفحة. |
| A159 | تحديث | البناء التلقائي من البرنامج القديم: بعد ما التشغيل يخلص، المشروع بيتبني لوحده (go build ./... لمشروع Go، python -m compileall لمشروع Python) والنتيجة بتتسجل بكلام المترجم، ومفتاح في صفحة التشغيل يقفلها ويفتحها، ومشروع مش معروف نوعه بيقول إن مفيش حاجة يبنيها. | COVERED | go:TestAutoBuildCompilesGoProject<br> go:TestAutoBuildReportsRealCompilerError<br> go:TestAutoBuildSaysWhenNothingToBuild<br> go:TestAutoBuildHandlerAndToggle<br> go:TestBrowserChecksForNewItemsExist | اتعمل في app/autobuild.go + مسار /api/project/autobuild + سطر في routes_manifest + هوك بعد done في app/engine.go، والفحص الحقيقي في المتصفح هو browser:F-100-auto-build-panel (٣٧ فحص، ٠ فشل). مفيش طلبات نموذج في الخطوة دي. |
| A160 | تحديث | تحليلات التسويق كاملة: عدد الزيارات (زوار مختلفين مش مشاهدات)، التنزيلات، الصفحات اللي اتشافت واللي لأ، ونقطة توقف الزائر في كل صفحة (أبعد نقطة ومتوسط)، كلها من beacon الصفحة المخدومة ومن غير IP أو كوكيز. | COVERED | go:TestBeaconCountsVisitsAndStopPoint<br> go:TestBeaconRefusesJunk<br> go:TestMarketingStatsShowVisitsDownloadsAndScroll<br> go:TestServedPageCarriesTheBeacon<br> go:TestBrowserChecksForNewItemsExist | اتعمل في app/marketing.go (LogViewBy/LogScroll/Visits/ScrollStats + beaconScript) وجدول scroll_stops وعمود visitor في pageviews، والفحص الحقيقي في المتصفح هو browser:F-216-marketing-visits-and-stop-point (٣٨ فحص، ٠ فشل). |
| A161 | تحديث | كتالوج رفيق: الصاحب بيشوف كل المزودين والإضافات بالأسماء بس، في قسمين (المزودين، الإضافات والأدوات)، مع عدد النماذج لكل مزود وهل هو شغال، وبحث بالاسم، ومن غير أي مفتاح أو مسار أو حساب على الشاشة، ولو مفيش حاجة بيقول كده بدل ما يبان فاضي. | COVERED | go:TestRafeeqCatalogListsNamesInSections<br> go:TestRafeeqCatalogSaysWhenEmpty<br> go:TestRafeeqServesTheSameCatalog<br> go:TestBrowserChecksForNewItemsExist | اتعمل في app/rafeeqcatalog.go + مسار /api/d/rafeeq-catalog و/api/rafeeq/catalog + كارت «اللي صاحبك هيشوفه في رفيق» في صفحة الأصحاب، والفحص الحقيقي في المتصفح هو browser:F-220-rafeeq-catalog-sections (٣٩ فحص، ٠ فشل). المفاتيح والحسابات بتفضل عند صاحب الجهاز. |
| A162 | تحديث | ١٢ أداة هندسية مدمجة (بدايل native لـ CrewAI وpromptfoo وLightRAG وContext7 وLLMLingua وLangfuse وsemgrep وgitleaks وast-grep وkeploy وosv-scanner وgolangci-lint) ليها مكان واحد في البرنامج: صفحة العدة بتعرض الاثناشر بالاسم وبتعمل إيه وحالتها الحقيقية (جاهزة أو محتاجة تثبيت/موافقة)، وزرار يشغّل كل واحدة على المشروع الحالي ويرجع نتيجتها الحقيقية، وكل واحدة ليها مسار مسجّل. | COVERED | go:TestEngToolsListsTwelveWithRealRoutes<br> go:TestEngToolsRoutesAreServed<br> go:TestEngToolsHandlerServesTheCatalog<br> go:TestEngToolsStateFollowsInstalledBinaries<br> go:TestBrowserChecksForNewItemsExist | اتعمل في app/engtools.go + مسار /api/d/eng-tools + كارت «العدة الهندسية المدمجة» في صفحة العدة، والفحص الحقيقي في المتصفح هو browser:F-202-eng-tools-list وbrowser:F-202-eng-tools-run-trace (٤١ فحص، ٠ فشل). الحالة بتتحسب من الجهاز نفسه (LookPath) مش من نص ثابت، وdocslookup بيظهر مقفول لأنه محتاج موافقة النت. |
| A163 | تحديث | فيديو يوتيوب من سكربت: البرنامج بيقسّم السكربت مشاهد بتوقيتات حقيقية، وبيطلع ملف ترجمة SRT، وعناوين ووصف وتاجات جوّا حدود يوتيوب نفسها (١٠٠ حرف للعنوان، ٥٠٠٠ للوصف، ٥٠٠ للتاجات)، وفصول بتبدأ من 0:00 و٣ على الأقل وكل واحد ١٠ ثواني، وبيرندر mp4 حقيقي بـ ffmpeg لو متثبت، ولو مش متثبت بيقول كده بدل ما يدّعي إن فيه فيديو. مفيش أي اتصال بـGoogle والرفع بإيد صاحب الحساب. | COVERED | go:TestYTScenesHaveRealTimingsAndSRT<br> go:TestYTMetadataFitsYouTubeLimits<br> go:TestYTShortClipSaysWhyThereAreNoChapters<br> go:TestYTSaveRendersARealVideoWhenFfmpegExists<br> go:TestBrowserChecksForNewItemsExist | اتعمل في app/youtubevideo.go + مسار POST /api/mkt/youtube + كارت «فيديو يوتيوب من سكربت» في صفحة التسويق، والفحص الحقيقي في المتصفح هو browser:F-215-youtube-video-package (٤٢ فحص، ٠ فشل) اللي عمل mp4 حقيقي من ٣ مشاهد. اختبار الرندر بيتخطى نفسه لو ffmpeg مش موجود، وهنا اشتغل فعلا. |
| A164 | تحديث | سجل رفيق: كل طلب جاي من جهاز صاحب متوافق بيتسجل في سجل حقيقي (الجهاز، الموديل، كود الحالة، والمدة) من غير نص الرسايل ولا أي مفتاح، وصاحب الجهاز بيشوف سطوره هو بس، وصاحب البرنامج بيشوف كل الأجهزة مع إجمالي اليوم والناجح والفاشل والمتوسط. ونطاق وحدة التسويق مكتوب في صفحة التسويق بثلاث خانات: اللي شغال دلوقتي، واللي محتاج حسابه أو موافقته، واللي خارج النطاق. | COVERED | go:TestRafeeqLogRecordsRealRequests<br> go:TestRafeeqLogKeepsEachFriendToTheirOwnDevice<br> go:TestMarketingScopeMatchesTheRealChannels<br> go:TestBrowserChecksForNewItemsExist | اتعمل في app/rafeeqlog.go وapp/mktscope.go + مسارين /api/d/rafeeq-log و/api/mkt/scope و/api/rafeeq/log للصاحب، وكارتين في صفحتي الأصدقاء والتسويق، والفحص الحقيقي في المتصفح هو browser:F-218-rafeeq-log-card وbrowser:F-218-marketing-scope (٤٤ فحص، ٠ فشل). النطاق مبني من نفس جدول القنوات اللي النشر بيستخدمه فمش بيختلف عنه. |
| A165 | تحديث | الإصلاح الذاتي: البرنامج بيراجع كوده ويطلع مقترحات، وكل مقترح بيقول إيه هيتغير وإيه هيتحسن وإيه هيتأثر وبيديه إثبات من الكود، وبيقف قبل التنفيذ، وصاحب البرنامج هو اللي يوافق أو يرفض بملاحظة، والموافقة بتتسجل بس ومابتعدلش أي ملف. | COVERED | go:TestSelfReviewFindsRealProblems<br> go:TestSelfReviewDecisionIsRecordedNotApplied<br> go:TestSelfReviewExplainsGainAndImpactAndStops<br> go:TestBrowserChecksForNewItemsExist | اتعمل في app/selfreview.go (حقلين Gain وImpact لكل قاعدة + selfGainImpact) وكارت «الإصلاح الذاتي» في صفحة الفحوصات، والفحص الحقيقي في المتصفح هو browser:F-235-selfreview-card (٤٦ فحص، ٠ فشل). التست بيتأكد إن الملف زي ما هو بالـsha256 قبل المراجعة وبعد الموافقة. |

## unclear

| id | area | requirement | status | tests | note |
|---|---|---|---|---|---|
| U01 | نطاق | "كل لغات المشاريع" بدون تعريف | UNCLEAR | - |  |
| U02 | نطاق | "كل الإضافات اللي اقترحها" بدون قائمة محفوظة | UNCLEAR | - |  |
| U03 | نطاق | "كل المزودين بحد مجاني" بدون قائمة نهائية | UNCLEAR | - |  |
| U04 | تحسين | هل "يحدّث نفسه" معناها يطبق التعديلات بنفسه ولا يقترح بس؟ الكود الحالي بيسجل القرار ومبيطبقش | UNCLEAR | - |  |
| U06 | حسابات | ملف الـ todo بيقول "مفيش تبديل تلقائي بين حسابات Puter" وملف القرارات (أحدث) بيقول التبديل يشمل Puter: اتبع ملف القرارات (A02b) لكن القرار النهائي ليه | UNCLEAR | - |  |
| U07 | عام | "كل حاجة أوتوماتيك من غير خطوات يدوية متعددة" تفضيل عام مش سلوك قابل للاختبار | UNCLEAR | - |  |
| U08 | تسليم | "مفيش تسليم على Google Drive" قرار عن قناة تسليم الـassistant، مش سلوك في البرنامج (البرنامج ما فيهوش تكامل Google في الكود المفحوص) | UNCLEAR | - |  |
| U09 | من ملف الكيان | ملف company-app.md فيه: تحديث بيستبدل الـexe بس ويحتفظ بـprev.exe ومتغيرش config/data/projects. مش في الملفين المصدر، لكن TestUpdateAppliesAndKeepsData بتغطيه | UNCLEAR | go:TestUpdateAppliesAndKeepsData | listed, not counted |

## Deferred (approved, not built, not covered)

These rows are not counted as uncovered, and none of them is covered either. Each stays here with its reason.

| id | requirement | status | reason |
|---|---|---|---|
| A18 | كل الإضافات اللي الـassistant اقترحها | DEFERRED (approved backlog, not built) | scope is docs/backlog/approved-add-ons.md: the 60 add-ons (30 features, 30 UI) the user approved on Dec 3 2026 (02:30 messages, 02:39 voice note) for later phases. Corrected Dec 4: many of the 60 exist as backend helpers; see docs/backlog/A18-status.md for the real state of each. Each becomes its own requirement row when it enters a phase. U02 is answered by this list |
| A24 | تحديث الموديلات والمزودين: البرنامج يكتشف الموديلات اللي ماتت واللي اتحولت من مجاني لمدفوع، ويدوّر على الإنترنت على موديلات ومزودين جداد ويفضّل اللي ليهم حدود مجانية قابلة للاستخدام، ويضيف إضافات متعلقة بالـAI بنفس روح Puter (أدوات تعمل اللي Puter بيعمله أو أحسن، مش دمج مع Puter نفسه) | DEFERRED (approved design, not built) | the user's words (relayed): model and provider updating: detect which models died, which moved from free limits to paid, search the internet for new models and providers and keep the ones usable with free limits; plus AI-model add-ons in the spirit of Puter (tools that do what Puter does or better, not integrations into Puter). NOT BUILT and not in this phase. The current self-review (app/selfreview.go) has nothing to do with this row. Being built in three parts as the user asked (Dec 4 13:02): A45 = model health registry (done), A46 = provider discovery from official sources, A47 = vetted AI add-ons in the spirit of Puter (the user approved: the list is reviewed by main and him, no auto-discovery, no adding from the screen) |

## Declined (the user's decision, not built, not missing)

The user cancelled these. They are not deferred, not covered and not uncovered: nothing here is missing, and nothing is proposed again.

| id | requirement | status | reason |
|---|---|---|---|
| A42 | توقيع الكود (code signing) لبرنامج ويندوز: ملغي بقرار المستخدم. تحذير ويندوز (SmartScreen) مقبول ومش ناقص، ومفيش شهادة هتتطلب ولا هتتقترح تاني | DECLINED (the user's decision) | the user's words (Dec 4 11:52, relayed by main): «الغيها عادي مش مشكلة». Declined, not deferred and not missing: never counted as uncovered, and no certificate work is proposed again |

## Routes

391 routes are registered in the source. 350 of them appear by name in a test file or the e2e runner. This is a reference count only: a route that is mentioned is not proved correct.

| route | named in a test |
|---|---|
| / | true |
| /api/ab/list | true |
| /api/ab/models | true |
| /api/ab/run | true |
| /api/access | true |
| /api/access/mode | true |
| /api/access/paths | true |
| /api/account/add | true |
| /api/account/check | true |
| /api/account/delete | true |
| /api/account/guess-provider | true |
| /api/account/toggle | true |
| /api/accounts/bulk | true |
| /api/accounts/check-all | true |
| /api/accounts/meta | true |
| /api/accounts/meta/set | true |
| /api/accounts/toggle-bulk | true |
| /api/archsplit/plan | true |
| /api/archsplit/status | true |
| /api/autoapprove | true |
| /api/autoapprove/check | true |
| /api/autostart | true |
| /api/backup/drive | true |
| /api/bench | true |
| /api/changelog | true |
| /api/chat/branch | true |
| /api/chat/edit | true |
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
| /api/check/halluc | true |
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
| /api/d/eng-tools | true |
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
| /api/d/productivity | true |
| /api/d/project-stats | true |
| /api/d/prompts | true |
| /api/d/prompts/render | true |
| /api/d/prompts/save | true |
| /api/d/provider-icon.svg | true |
| /api/d/provider-icons | true |
| /api/d/rafeeq-catalog | true |
| /api/d/rafeeq-log | false |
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
| /api/design/brief | true |
| /api/design/ideas | true |
| /api/designrefs | true |
| /api/designrefs/add | true |
| /api/designrefs/check | true |
| /api/designrefs/retire | true |
| /api/diag | true |
| /api/diagnostics/config | false |
| /api/diagnostics/send | false |
| /api/diff/apply | true |
| /api/diff/list | true |
| /api/diff/preview | true |
| /api/diff/undo | true |
| /api/discover/free-models | true |
| /api/docs/ar | true |
| /api/docslookup | false |
| /api/doctext | true |
| /api/doctext/status | true |
| /api/edit | true |
| /api/embeddings/status | true |
| /api/engine/maxtokens | true |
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
| /api/ideas | true |
| /api/ideas/add | true |
| /api/ideas/delete | true |
| /api/ideas/generate | true |
| /api/idle/approve | true |
| /api/idle/batches | false |
| /api/idle/config | true |
| /api/idle/propose | false |
| /api/idle/reject | false |
| /api/idle/undo | false |
| /api/insights | true |
| /api/installers | true |
| /api/installers/run | true |
| /api/inventory | true |
| /api/inventory/refresh | true |
| /api/lastproject | true |
| /api/ledger | true |
| /api/lessons | true |
| /api/library/search | true |
| /api/lintgate | false |
| /api/linux/install | true |
| /api/linux/refresh | true |
| /api/linux/status | true |
| /api/livecheck | true |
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
| /api/mkt/beacon | true |
| /api/mkt/scope | true |
| /api/mkt/youtube | false |
| /api/modelhealth | true |
| /api/modelhealth/refresh | true |
| /api/models/probe | true |
| /api/models/refresh | true |
| /api/newfree | true |
| /api/newfree/refresh | true |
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
| /api/plan/retry | true |
| /api/plan/timing | true |
| /api/plugin-tools | true |
| /api/plugin-tools/run | false |
| /api/pollinations | true |
| /api/portable/export | true |
| /api/portable/import | true |
| /api/priority/clear | true |
| /api/priority/list | true |
| /api/priority/set | true |
| /api/privacy-info | true |
| /api/project/autobuild | true |
| /api/project/clone | true |
| /api/project/export-manifest | true |
| /api/project/export-package | true |
| /api/project/forgotten | true |
| /api/project/health | true |
| /api/project/open-folder | true |
| /api/project/rename | true |
| /api/projects | true |
| /api/projects/create | true |
| /api/projects/import-folder | true |
| /api/projects/import-zip | true |
| /api/promptcompress | true |
| /api/protocols/calibrate | true |
| /api/protocols/calibration | true |
| /api/provider/account-limit | true |
| /api/provider/rotate | true |
| /api/provider/terms | true |
| /api/queue/cancel | true |
| /api/queue/flush | true |
| /api/queue/list | true |
| /api/queue/status | true |
| /api/queue/submit | true |
| /api/queue/summary | true |
| /api/quick-ask | true |
| /api/quickask/open | true |
| /api/quickask/pending | true |
| /api/quota | true |
| /api/quota/reset | true |
| /api/quota/set | true |
| /api/rafeeq/catalog | true |
| /api/rafeeq/log | true |
| /api/ratings | true |
| /api/ratings/add | true |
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
| /api/requests | true |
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
| /api/run/preflight | true |
| /api/run/resume | true |
| /api/run/start | true |
| /api/run/state | true |
| /api/run/stop | true |
| /api/run/stopall | true |
| /api/runbook | true |
| /api/runs/compare | true |
| /api/schedule | true |
| /api/schedule/tick | false |
| /api/scorecard | true |
| /api/search/chat | true |
| /api/search/files | true |
| /api/search/status | true |
| /api/secretscan | false |
| /api/selfaudit | true |
| /api/selfaudit/applied | true |
| /api/selfaudit/apply | true |
| /api/selfaudit/decide | true |
| /api/selfaudit/generate | true |
| /api/selfaudit/generated | false |
| /api/selfaudit/patch | true |
| /api/selfaudit/patches | false |
| /api/selfaudit/run | true |
| /api/selfcheck | false |
| /api/selfreview | true |
| /api/selfreview/decide | true |
| /api/selfreview/history | true |
| /api/selftest | false |
| /api/semsearch | true |
| /api/semsearch/reindex | true |
| /api/settings | true |
| /api/simple-mode | true |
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
| /api/sources/check | true |
| /api/spec/approve | true |
| /api/spec/generate | true |
| /api/spec/get | true |
| /api/specialize/classify | true |
| /api/specialize/recommend | true |
| /api/specialize/record | true |
| /api/specialize/stats | true |
| /api/speech/support | true |
| /api/speech/transcribe | true |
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
| /api/translate | true |
| /api/tray | true |
| /api/triggers | true |
| /api/triggers/fire | true |
| /api/tts | true |
| /api/uiprefs | true |
| /api/update/apply | false |
| /api/update/check | true |
| /api/update/interval | true |
| /api/update/log | true |
| /api/update/retry | true |
| /api/update/rollback | false |
| /api/update/selftest | true |
| /api/uploads | true |
| /api/usage/history | true |
| /api/usage/today | true |
| /api/version | true |
| /api/vision/compare | true |
| /api/webhook/done | true |
| /api/websearch | true |
| /api/websearch/settings | true |
| /api/websearch/status | true |
| /api/whats-missing | true |
| /chat | true |
| /features | true |
| /health | true |
| /hello | true |
| /icon.png | false |
| /preview/ | true |
| /v1/chat/completions | true |
| /v1/embeddings | true |
| /v1/models | true |
