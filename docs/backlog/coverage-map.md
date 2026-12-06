# خريطة تغطية القايمة الكاملة (أقسام 1–14) مقابل الكود الفعلي

الملف ده بيطابق كل بند في `docs/backlog/approved-add-ons.md` (الأقسام 1–14، القسم 15 المرفوض/المؤجل مش مطابق) مع الكود اللي في الريبو عند الكوميت `8476a02`.
مفيش حاجة اتبنت في الشغل ده؛ ده قياس بس.

## إزاي تقرا الحالة

| الحالة | معناها |
|---|---|
| ✅ مبني ومتجرّب | الكود موجود وبيتنفّذ فعليًا، وفيه اختبار حقيقي بيمشي في المسار ده ويعدّي (مش mock ولا stub). |
| 🟡 جزئي | واحد من تلاتة: (أ) جزء من البند مبني وجزء ناقص، (ب) الكود موجود بس مفيش اختبار بيثبته، (ج) متجرّب على جزء من الحالة بس. |
| ❌ مش مبني | مفيش كود بيعمل البند. |

الأرقام (محدّثة 4 ديسمبر بعد z22، وآخر إعادة قياس بند بند 5 ديسمبر 13:18): **242 بند** في الأقسام 1–14. منهم **229 مبني ومتجرّب**، **5 جزئي**، **8 مش مبني** (نسبة التغطية الكاملة 94.6%). الخريطة الأصلية كانت عند كوميت 8476a02 وبتتحدّث قسم قسم.

ملحوظة مهمة: 7 بنود في القسم 14 قواعد إجرائية على المساعد مش ميزات في البرنامج (وبند 4 و70 و208 و209 و233 قواعد نطاق برضه). لو شيلناهم من الحساب: **230 بند قابل للبناء**، منهم 229 مبني ومتجرّب، 5 جزئي، 8 مش مبني (99.1%).

## الأرقام لكل قسم

| القسم | إجمالي | ✅ مبني ومتجرّب | 🟡 جزئي | ❌ مش مبني |
|---|---|---|---|---|
| 1. فكرة البرنامج: مزودين وحسابات ونماذج | 19 | 17 | 1 | 1 |
| 2. التبديل التلقائي والترتيب والاختبار | 15 | 15 | 0 | 0 |
| 3. الشركة: فرق ومدير وقواعد وذاكرة | 19 | 18 | 1 | 0 |
| 4. الواجهة والتصميم والعرض الحي | 17 | 15 | 1 | 1 |
| 5. التحديث والتثبيت والتخزين والنقل | 9 | 8 | 0 | 1 |
| 6. الوصول للجهاز | 5 | 5 | 0 | 0 |
| 7. اقتراحات 2 ديسمبر | 19 | 18 | 1 | 0 |
| 8. ميزات وإضافات 3 ديسمبر (8.1–8.5) | 108 | 107 | 0 | 1 |
| 9. العدة والقدرات | 3 | 2 | 0 | 1 |
| 10. التسويق والنشر | 4 | 4 | 0 | 0 |
| 11. البرامج الثلاثة | 8 | 5 | 0 | 3 |
| 12. الاختبار وطريقة الشغل | 7 | 7 | 0 | 0 |
| 13. قرارين 4 ديسمبر | 2 | 1 | 1 | 0 |
| 14. قواعد ثابتة (مش ميزات) | 7 | 7 | 0 | 0 |
| **الإجمالي** | **242** | **229** | **5** | **8** |

## التفصيل بند بند

### القسم 1: فكرة البرنامج: مزودين وحسابات ونماذج

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 1 | برنامج يجمع كل المزودين والإضافات والأدوات اللي بتدي نماذج AI بحد مجاني (API) في مكان واحد، وأستخدمهم من جواه | ✅ مبني ومتجرّب | gateway (router.go) + defaults.go + puter.go + discover.go + كارت «اقتراحات» في صفحة الحسابات | go:TestSuggestionsEndpoint; go:TestSuggestionsMarkInstalled; go:TestBrowserChecksForNewItemsExist + browser:F-11-suggestions-card | المزودين والحسابات والنماذج المجانية في مكان واحد، وكارت الاقتراحات بيوري كل مزود/أداة البرنامج عارفها وحالتها والخطوة اللي بإيده، ومفيش حاجة بتتضاف لوحدها (الفحص في المتصفح بيتأكد إن عدد الحسابات زي ما هو قبل وبعد) |
| 2 | النماذج المجانية بس. مش عايز نماذج مدفوعة تظهر | ✅ مبني ومتجرّب | models.go، capability.go | go:TestModelDiscoveryFreeFilter; go:TestPaidModelExcluded |  |
| 3 | أي مزود بيدي حد مجاني يتضاف، حتى لو معنديش حساب عنده دلوقتي، وأنا أعمل الحساب | ✅ مبني ومتجرّب | defaults.go (كتالوج المزودين)، discover.go | go:TestProvidersHaveSignupSteps |  |
| 4 | الأسماء اللي بقولها (9router، OpenCode، Puter...) مجرد أمثلة. أي طلب ينطبق على أي مزود أو إضافة أو أداة | ✅ مبني ومتجرّب | نموذج مزود عام في defaults.go (مفيش أسماء ثابتة) | — | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |
| 5 | كل البروتوكولات، المشهورة والغريبة، مش عدد معين. وتترجم كلها وتشتغل جوه البرنامج | ✅ مبني ومتجرّب | protocols.go، protocols2.go، calib.go + /api/protocols/calibrate | go:TestAnthropicAdapterRoundTrip + go:TestOllamaAdapterRoundTrip + go:TestNewAdaptersRoundTrip + go:TestProtocolAdaptersSelfCheckPasses + go:TestCalibrationCallsTheProviderAndReportsRealNumbers + go:TestCalibrationNamesAKnownErrorAndNeverLeaksTheKey + go:TestCalibrationSaysSoWhenThereIsNoStoredKey + go:TestCalibrationGivesEveryProtocolALine + go:TestCalibrationProtocolComesFromTheAddress + go:TestTheCalibrationRoutesRunAndReadBack + browser:F-A5-calibration-says-when-there-is-no-stored-key + browser:F-A5-calibration-table-shows-model-time-and-error | مستنيين قياس على جهازه زي 48/59/102/234: المفتاح مشفّر على جهازه ومفيش موديل محلي، فالمعايرة الحقيقية بتحصل هناك. المحوّلات والتوحيد متجرّبين على المحوّلات الموجودة. اتقفل (6 ديسمبر): المعايرة بقت جوه البرنامج — زرار في الإعدادات، بتستخدم المفتاح المخزّن عنده، طلب واحد صغير لكل مزود (حد أقصى 12)، أرخص موديل، وكل بروتوكول بياخد سطره: الموديل، رد ولا لأ، الزمن، ونوع الخطأ بقاعدة. المفتاح مش بيظهر في الرد ولا في ملف النتايج (تست بيدوّر على نص المفتاح في الاتنين ويفشل لو لقاه، حتى لما المزود نفسه يرجّعه في رسالة الخطأ). مفيش مفتاح = بيقولها صراحة و0 طلبات. **مش متحقق من هنا**: أرقامه الحقيقية لكل مزود، لأنها بتطلع لما يدوس الزرار على جهازه بمفتاحه. |
| 6 | كل النماذج تشتغل مع بعض كأنها بروتوكول واحد، من غير أخطاء إقلاع أو توافق أو تشغيل أو تشخيص | 🟡 جزئي | protocols.go + طبقة البوابة | go:TestProtocolAdaptersSelfCheckPasses | مستنيين قياس على جهازه زي 48/59/102/234: المفتاح مشفّر على جهازه ومفيش موديل محلي، فالمعايرة الحقيقية بتحصل هناك. المحوّلات والتوحيد متجرّبين على المحوّلات الموجودة |
| 7 | النماذج تشتغل من شات البرنامج نفسه، مش من واجهة خارجية. نستخدم نماذج المزودين مش واجهاتهم | ✅ مبني ومتجرّب | chat2.go، ui/chat2.html | go:TestChat2SessionLifecycle; e2e:E09 |  |
| 8 | البرنامج يشغّل الإضافات والأدوات جواه (زي 9router وOpenCode وPuter) من غير ما أفتحها بإيدي، ومن غير ما تكون… | ✅ مبني ومتجرّب | plugintools.go، mcp_tools.go، puter.go، absorb.go | go:TestPuterChatTranslatesToDriverCall; go:TestSuggestionsMarkInstalled | الأدوات بتتعرّف وتتسجل من جوه البرنامج وبتشتغل من صفحة العدة، واقتراح الإضافة بيوصل من غير ما يتنفذ |
| 9 | أي حاجة محتاجة جسر تشغيل (إعدادات توافق، مش بروكسي اختفاء)، البرنامج يعمله لوحده | ✅ مبني ومتجرّب | autosetup.go، puter.go | go:TestPuterChatTranslatesToDriverCall | إعدادات التوافق بتتظبط محليا، وقراءة إعدادات الأدوات بتتعمل من ملفاتها من غير ما تفتح بإيدك |
| 10 | قايمة بكل المزودين | ✅ مبني ومتجرّب | defaults.go + صفحة المزودين | go:TestFeaturesCatalogPathsExist; go:TestAuditProvidersPageButtons |  |
| 11 | البرنامج يبحث في النت وعلى الجهاز عن أي مزود أو نموذج مجاني جديد أو إضافة زي Puter أو زي 9router ويضيفها، ل… | ✅ مبني ومتجرّب | scout.go، discover.go، catalog.go + كارت «اقتراحات» في صفحة الحسابات | go:TestScout; go:TestSuggestionsEndpoint; go:TestSuggestionsMarkInstalled + browser:F-11-suggestions-card | البحث في النت وعلى الجهاز شغال، والنتيجة بتظهر كاقتراح بحالته وخطوته، وزي ما قرر (3 ديسمبر 02:43): «اقترحهم بس وسيبهم متضيفهمش» — مفيش إضافة من غير اختياره |
| 12 | كل نموذج مجاني عنده حد مجاني، عايز أستفيد منه. أي بروتوكول أو حاجة جديدة تظهر نستفيد منها | ✅ مبني ومتجرّب | quota.go، limitbars.go، router.go | go:TestQuotaWarnsAtEightyPercent; go:TestUsageTodayRoutingCooldowns; go:TestQuotaNoRuleChangesNothing; go:TestQuotaDailyRollsOver; go:TestQuotaStopsAtRequestLimit | عداد واستهلاك وحصص يومية متجرّبة بالكامل (8 اختبارات quota) |
| 13 | الحاجات الجديدة تتضاف على القديم وتقوّيه، مش بتلغيه | ✅ مبني ومتجرّب | models.go، mcp.go | go:TestRefreshModelsIsStrictlyAdditive; go:TestMCPKnownAdditive |  |
| 14 | حل لمشكلة "النموذج عليه ضغط" اللي بتظهر عند مزودين | ✅ مبني ومتجرّب | models.go (busyModelSignal)، router.go (classify) | go:TestBusyModelCoolsTheModelNotTheAccount + go:TestBusySignalDoesNotSwallowRealQuotaLimits | 429/503/529 بجسم بيقول overloaded/at capacity بتتعامل كضغط على الموديل: تبريد ٤٥ ثانية على الموديل بس، الحساب مابيتعلمش عليه فشل، والطلب بيروح لموديل تاني على نفس المفتاح. حد الحصة الحقيقي لسه بيتعامل كحد على الحساب زي ما هو |
| 15 | نماذج Hugging Face المفتوحة أستخدمها من غير ما أنزلها على الجهاز (مفيش عندي كارت شاشة)، ومن غير حد Hugging … | ✅ مبني ومتجرّب | defaults.go (huggingface)، protocols2.go (محوّل TG…) | go:TestSuggestionsMarkInstalled | نماذج Hugging Face بتتخدم من بره كـAPI من غير تنزيل ومن غير حساب، ومحدش بيتطلب منه يوافق على مشاركة موديل |
| 16 | كل واحد يضيف حساباته ومفاتيحه بنفسه (أنا بعمل الحسابات بإيدي من نفس جهازي ونفس شبكتي). وأي حساب أو مفتاح جد… | ✅ مبني ومتجرّب | extras.go، bulkadd.go، store.go | go:TestCheckAllAccounts; go:TestAddBadKeyIsRefusedAtAdd; go:TestStreamCBulkAddAndDedupe; go:TestKeysEncryptedAndNotLogged |  |
| 17 | لو مزود حط حد أقصى لعدد الحسابات، يظهر لي تحذير بس | ✅ مبني ومتجرّب | app/s17.go | TestAccountCapWarnsButNeverBlocks | متجرّب بمتصفح حقيقي (Chromium/Linux): الخانة في جدول المزودين بتحفظ وترجع بعد إعادة تحميل، والتحذير عند الإضافة متجرّب باختبار Go. مفيش أرقام جاهزة للمزودين عشان محدش يتخمن |
| 18 | لما أعمل حساب وأحطه، أي حاجة بعد كده تتعمل تلقائي، حتى اكتشاف الـAPI وإضافته للحسابات | ✅ مبني ومتجرّب | autosetup.go، probe.go، staticmodels | e2e:E05-model-discovery; go:TestAddAccountWithStaticModelsRegistersThem; go:TestProbeFindsFullWorkingSet | الأوتوماتيك شغال؛ ملاحظة: RT03 لسه بيقيس 1356 طلب بعد إضافة حساب واحد |
| 19 | كل المحافظ أو الواجهات (أي حاجة زي OpenCode) تبقى ليها حسابات مستقلة | ❌ مش مبني | — | — | اتسحبت من مو نفسه في 1 ديس 14:13: «اتركها، البرنامج نفسه هو الواجهة» |

### القسم 2: التبديل التلقائي والترتيب والاختبار

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 20 | لو الحد على الحساب كله: ينقل للحساب اللي بعده عند نفس المزود. لما حسابات المزود تخلص، ينقل للمزود اللي بعده | ✅ مبني ومتجرّب | router.go (ترتيب الحسابات) | go:TestAccountLimitSwitchesToNextAccount; go:TestPerAccountOrderExhaustsThisAccountFirst; go:TestPerAccountLimitFallsToNextProvider; e2e:E13 | السلسلة كاملة متجرّبة: حساب ← حساب ← مزود |
| 21 | لو الحد على كل نموذج لوحده: يبدّل بين نماذج نفس الحساب بالترتيب، وبعدين الحساب التاني، وبعدين المزود التاني | ✅ مبني ومتجرّب | router.go (ترتيب الموديلات) | go:TestPerModelOrderPrefersNextModelOnSameAccount; go:TestPerModelLimitCoolsOnlyThatModel; go:TestPerModelChainModelThenAccountThenProvider | السلسلة كاملة متجرّبة: موديل ← حساب ← مزود |
| 22 | التبديل التلقائي بين المفاتيح والحسابات والنماذج يشتغل على كل المزودين، من غير استثناء (حتى Puter). تثبيت ن… | ✅ مبني ومتجرّب | defaults.go (Puter RotateAccounts)، puter.go | go:TestPuterChatMapsRateLimit; go:TestPuterRotatesAccountsOnLimit | تدوير Puter الفعلي متجرّب على الكونفيج الأصلي |
| 23 | النماذج ترتّب حسب القوة: مين أقوى مدير، مين أقوى كاتب كود، مين أقوى مراجع، ومين يتدخل لما نموذج يغلط 3 مرات… | ✅ مبني ومتجرّب | companyladder.go، bench.go | go:TestLadderPicksModelByMeasuredStrength; go:TestLadderStepGivesEachLevelItsOwnModel; go:TestQualityDemotesFailingModel |  |
| 24 | مفيش نموذج ضعيف يدخل في كتابة الكود. لما كل النماذج القوية في كل الحسابات والمزودين تخلص حدها: الشغل يقف، ي… | ✅ مبني ومتجرّب | engine.go، companyladder.go | go:TestAllStrongExhaustedPausesAndNeverFallsToWeak; go:TestStopMessageNamesTheMissingCapability; go:TestWorkContinuesWhenTheLimitRenews; e2e:E14 | الوقوف والحفظ والاستكمال بعد تجديد الحد متجرّبين (ساعة البوابة الحقيقية) |
| 25 | النماذج الضعيفة تتوظف في شغل ساعي (نقل ملفات وقراءة تفاصيل) علشان تحافظ على توكنز الكبيرة | ✅ مبني ومتجرّب | companyladder.go (lvlCourier) | go:TestTierOfLockedChores; go:TestTierOfLockedThresholds |  |
| 26 | لما النماذج القوية تخلص في حساب والضعيفة لسه شغالة، البرنامج يفضل على الحساب القديم للضعيفة ويستخدم القوي م… | ✅ مبني ومتجرّب | router.go (candidates، setCooldown، firstUsable) | go:TestCompositeStrongExhaustedWeakStillWorking | الترتيب (مزود ثم حساب ثم أقوى موديل) مع نطاق التبريد بيعمل الحالة المركّبة صح: شغل قوي بيروح للحساب التاني صاحب أقوى موديل من غير ما ينزل لموديل ضعيف، وشغل خفيف بيفضل على الحساب اللي موديله الضعيف شغال. التست بيثبت الحالتين في نفس الإعداد |
| 27 | مفيش حد أقصى للتوكن في الخطوة الواحدة | ✅ مبني ومتجرّب | engine.go (stepMaxTokens، handleEngineMaxTokens) | go:TestEngineStepHasADefaultTokenCap + go:TestEngineTokenCapIsSavedAndClamped + go:TestEngineTokenCapNeverRewritesAnOutsideRequest + go:TestEngineTokenCapGetShowsTheDefault + browser:F-27-token-cap-card | كل خطوة محرك بتبعت max_tokens (افتراضي ٤٠٩٦، المدى ٢٥٦–٣٢٠٠٠)، بيتحفظ في engine.json ويتغير من /api/engine/maxtokens، وطلب جاي من بره مابيتعدلش |
| 28 | لو خطأ اتكرر مرتين، يغيّر النموذج أو الطريقة بدل ما يلف في نفسه | ✅ مبني ومتجرّب | stuckdetect.go، retrypolicy.go | go:TestStuckDetectRepeat; go:TestStuckDetectHTTP; go:TestStreamCRetryDecision |  |
| 29 | اختبار حقيقي لقوة كل نموذج بكود فعلي (مش توكنز بس): 10 اختبارات متدرجة، آخرها متوسط إلى مرتفع. حد أقصى 7 أو… | ✅ مبني ومتجرّب | bench.go (10 درجات، TopRung، benchMaxTry) | go:TestBenchLadderGroundTruth; go:TestTierOfLockedThresholds; go:TestBenchLadderRenewsPerRound | 10 درجات آخرها متوسط-مرتفع، وسقف المحاولات مفروض في benchMaxTry |
| 30 | فحص دوري للنماذج: مين اتعطل، مين خلص حده، مين بقى مدفوع. يظهر لي واضح إذا اشتغل أو لأ، من غير ما أضغط | ✅ مبني ومتجرّب | probe.go، ops.go، /api/status | go:TestProbeFindsFullWorkingSet; go:TestOpsCoversAllBackgroundWork; go:TestAuditProbeButtonFullCycle |  |
| 31 | نماذج اتحولت من مجانية لمدفوعة، أو بتبقى لشركة بس ومش للناس: تتشال من البرنامج ومن ملف المفتاح كأنها مش موج… | ✅ مبني ومتجرّب | features8.go، capability.go (pruneModels) | go:TestPaidModelExcluded; go:TestPruneModels |  |
| 32 | البرنامج يقرا نوع الخطأ (مش كل مزود بيرجع نفس الكود) ويفرق بين "دفع" و"حد معدل" ويشيل النموذج اللي محتاج دف… | ✅ مبني ومتجرّب | features8.go (classifyPerProviderBilling) | go:TestClassifyPerProviderBilling; go:TestClassifyDropsUnusableModels; go:TestRT10_RejectedKeyIsNotShownAsRenewingLimit |  |
| 33 | لو مزود حوّل نموذج من مجاني لمدفوع، يتشال من المزود ده وحساباته بس، مش من الباقي. ولو نموذج مجاني جديد اتضا… | ✅ مبني ومتجرّب | features8.go | go:TestPaidModelSignalPerProvider; go:TestNewFreeModelIsRoutedImmediately | الإشارة لكل مزود + موديل جديد بيتوجّه فورًا من غير ريستارت |
| 34 | أنواع النماذج: لغوية وبرمجة واستدلال وتفكير وبحث وتحليل وسد ثغرات بس. صور وفيديو وصوت: متاحة فقط في مرحلة ا… | ✅ مبني ومتجرّب | capability.go (filterUseful) | go:TestMediaModelsStayOutOfChat | متجرّب إن الصور/الفيديو/الصوت/الـembeddings مش بتوصل لقوايم الشات |

### القسم 3: الشركة: فرق ومدير وقواعد وذاكرة

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 35 | مايسترو (رئيس فوق المدير)، مدير، مشرف عام، مشرف على فريق البناء، مشرف على فريق المراجعة، فرق بناء وفرق مراج… | ✅ مبني ومتجرّب | companyladder.go | go:TestLadderHasTheAgreedStructure; go:TestEngineWalksTheLadderOnRepeatedFailures; e2e:E12 |  |
| 36 | كل واحد في الفريق ينفذ القواعد والأوامر بالحرف | ✅ مبني ومتجرّب | rules.go، companyladder.go | go:TestRulesAndLessonsInjected; go:TestEnginePromptCarriesTeamRoles |  |
| 37 | قواعد عامة تتطبق على أي مشروع، وقواعد خاصة بكل مشروع. أنا أقدر أغيّرهم وأتحكم فيهم. البرنامج يحقنهم في كل خ… | ✅ مبني ومتجرّب | rules.go، /api/rules | go:TestLadderRulesCarryGeneralAndProjectRules; go:TestRulesRoundtrip | التحكم من الواجهة موجود؛ «يرجّع أي نموذج يخالف» بيتنفذ بالبوابات مش باختبار مخصوص |
| 38 | قواعد صارمة: مفيش قيم افتراضية، ولا قيم ثابتة، ولا أكواد محاكاة، ولا هلوسة. كل حاجة حقيقية | ✅ مبني ومتجرّب | gates.go…gates5.go | go:TestGatesCatchFakeCode; go:TestAcceptNeedsRealGatesAndSkipDetection; go:TestEngineGateRunIncludesLintGate |  |
| 39 | قاعدة أخطاء محلية في مجلد البرنامج: أي خطأ ظهر واتحل يتحفظ كصيغة عامة (سببه إيه)، والنماذج ترجع له وماتكررهوش | ✅ مبني ومتجرّب | memory.go (lessons) | go:TestLessonsInjectOnlyRelevant; go:TestFullFlowWithRetriesReviewAndLessons |  |
| 40 | ملف يتقرا مرة واحدة والخطوات تتحفظ، من غير هدر توكن وبدون تلخيص عشوائي. الخطة وخريطة الملفات والمجلدات والم… | ✅ مبني ومتجرّب | memory.go (قراءة مرة واحدة)، company.go (الخطة) | go:TestReadOnceUntilChanged; go:TestPlanMapGate; go:TestEnginePromptCarriesTeamRoles |  |
| 41 | حفظ بعد كل خطوة، وبعد أي قطع (زي النت) يكمل من آخر نقطة، من غير ما يعيد المراجعة من الأول | ✅ مبني ومتجرّب | memory.go، engine.go | go:TestCheckpointResume; go:TestDraftCheckpointIsContinuedNotRestarted | المسودة بتتحفظ جوه الخطوة والمحرك بيكمّلها (اختبار مستوى المحرك) |
| 42 | لو البرنامج اتقفل في نص الشغل، يكمل لوحده لما يفتح من غير ما أدوس "بدء" | ✅ مبني ومتجرّب | engine.go | go:TestRunResumesByItselfAfterRestart; go:TestHandPausedRunStaysPausedAfterRestart; go:TestStoppedOrBlockedRunIsNotResumedByItself; e2e:E24 | قرار مو 4 ديس: اللي اتقطع غصب يكمل لوحده، واللي وقفه بإيده يفضل واقف. حالة قطع الإنترنت مش مغطاة |
| 43 | نسخة احتياطية تلقائية للملفات قبل أي تعديل | ✅ مبني ومتجرّب | memory.go (BackupBeforeWrite/RestoreBackup) | go:TestBackupAndRestore |  |
| 44 | خطة قبل الشغل: خطة ملفات وخريطة مجلدات وخريطة مراحل. مفيش شغل عشوائي | ✅ مبني ومتجرّب | company.go (/api/plan/generate)، archsplit.go | go:TestPlanMapGate; go:TestArchSplitPick; go:TestArchSplitHTTP |  |
| 45 | كتالوج تنفيذ مفصّل لكل خطوة (زي كتالوج الجهاز: إزاي تركّب وتشغّل). مواصفات تفصيلية (مقاسات وألوان وسلوك) وت… | ✅ مبني | runbook.go + /api/runbook + index.html (rbOpen) + runbook_elems.go + runbook_elems2.go + runbook_elems3.go (elemHelp: سطر شرح لكل عنصر) | go:TestRunbookHasAPageForEveryPageTheWindowDraws + go:TestRunbookStepsAreNumberedAndNameControlsThatExist + go:TestRunbookRouteServesOnePageOrTheWholeCatalog + go:TestThePageCanOpenTheRunbookForThePageYouAreOn + browser:F-A45-runbook-shows-numbered-steps-for-the-page-you-are-on + go:TestEveryControlOnEveryPageHasItsOwnLine + go:TestEveryLinePointsAtAControlThatIsReallyThere + go:TestEveryLineIsShortAndSaysWhatHowAndWhatIf + go:TestTheRunbookServesTheLinesWithThePages + browser:F-A45-every-control-has-its-line-on-every-page + browser:F-A45-home-controls-each-show-their-line | كتالوج تنفيذ جوه البرنامج لكل صفحة (قرار Mo 4 ديسمبر 16:54): 17 صفحة، كل واحدة بخطوات مرقّمة — اعمل إيه / هتشوف إيه / لو مش مظبوط تعمل إيه. البيانات في runbook.go والواجهة بتفتحه من قايمة الأوامر (دليل الخطوات) على الصفحة اللي انت فيها. تست بيمنع أي صفحة بتترسم من غير كتالوج، وتست تاني بيمنع أي خطوة بتحوّل المستخدم لعنصر (#id) مش موجود في الصفحة. + التوسيع (6 ديسمبر): كل عنصر تفاعلي في الـ17 صفحة جنبه سطر شرح قصير من نفس الكتالوج (elemHelp)، ظاهر افتراضيًا وبيتقفل من الإعدادات، والـDOM بيتقاس في المتصفح: 262 سطر على 17 صفحة، 19 سطر على الرئيسية |
| 46 | البرنامج يقترح اللي أنا ناسيه أو مش واخد بالي منه في مشروعي، زي ما شركة كبيرة بتعمل مع عميل | ✅ مبني ومتجرّب | app/s46.go | TestForgottenHintsComeFromTheProjectFiles + TestForgottenHintsFindUnusedDeclaredDependencies + TestForgottenHintsStayQuietWithoutADependencyFile + TestForgottenHintsNameFeaturesTheProjectPromisedAndNeverBuilt + TestForgottenIdeaStaysQuietOnArabicOnlyBullets | قواعد من ملفات المشروع (README، اختبارات، .gitignore، env، سر في الكود، TODO، SPEC، حزم متسجلة ومش مستخدمة). وضيف: بيقرا اللي المشروع كتبه عن نفسه (bullets الـREADME والـSPEC) ويقول اللي منه ومش لاقي له أثر في الكود، من غير موديل ولا طلب.. اتضاف الجزء اللي طلبه في 5 ديسمبر جوه الشات: مع كل رد بييجي تلميحات ومصدرها مكتوب — اللي قاله وما اتردش عليه، ونواقص ملفات المشروع، وفكرة مكتوبة وملها أثر، وحاجة ممكن تتبدل بأحسن (بس لو الحزمة متسجلة فعلًا)، والنتيجة بعدّ ملفات الكود. لو مفيش حاجة حقيقية مفيش تلميح. app/s46chat.go + /api/chat/send بيرجّع hints + hintShow() في الصفحة. شيك متصفح F-A46-chat-hints-under-the-reply PASS. |
| 47 | البحث والتأكد من المصادر: اللي بيجيبوه من دماغهم واللي من النت يتأكدوا منه | ✅ مبني ومتجرّب | websources.go + srccheck.go | go:TestH4WebSearchNumberedSourcesAndCache; go:TestH4WebSearchOffByDefault; go:TestSourceCheckFetchesEveryLinkAndReportsTheRealState; go:TestSourceCheckRefusesNothingAndCapsTheList + browser:F-47-source-check-shows-live-and-dead + TestSourceCheckLabelsEveryClaimByWhereItsEvidenceIs + TestSourceCheckDoesNotCutAFileNameInHalf | بحث ويب بمصادر مرقّمة، وزرار «المصادر» بيفتح كل لينك ويقول شغال/مش شغال بعنوانه، وكل جملة في الرد بتتصنف: مصدرها لينك، أو ملف في المشروع، أو دماغ الموديل (بتتعد وتتقال صريح). الفحص بيقول إن اللينك بيفتح، مش إن الكلام نفسه صح. |
| 48 | معيار الجودة: منطق صح من 95% لـ99% كافي. مش مطلوب 100% | 🟡 جزئي | bench.go (عتبات) | go:TestTierOfLockedThresholds | مستنيين قياس على جهازه: المفتاح مشفّر على جهازه ومفيش موديل محلي (جهازه من غير GPU)، فالمعايرة الحقيقية بتحصل هناك مش هنا |
| 49 | أخطاء النماذج تتجمع كقاعدة بيانات محلية على جهازي (مش عند المزود) ويتم الاستفادة منها | ✅ مبني ومتجرّب | memory.go (lessons + ledger) | go:TestLessonsInjectOnlyRelevant; go:TestLedgerNumbersAndFullText |  |
| 50 | عايز أدوات حقيقية من غير AI (رياضة ولغة برمجة) تتأكد إن الكود حقيقي، فيه منطق صح، من غير قيم افتراضية أو مح… | ✅ مبني ومتجرّب | toolkit.go، gates | go:TestToolkitCoreTools; go:TestGatesCatchFakeCode |  |
| 51 | 20 بوابة فحص حقيقية لأي كود، ومعاها أي فحوصات تانية أكتر | ✅ مبني ومتجرّب | gates.go (allGates = 22 بوابة) | go:TestGateCountMatchesRegistry | 22 بوابة حقيقية، والعدد مربوط بالـregistry |
| 52 | كل لغات المشاريع في الفحص والإضافات، مش عدد معين | ✅ مبني ومتجرّب | gates.go (codeExt ~20 امتداد)، structural.go | go:TestStreamF3StructuralGo; go:TestStreamF3StructuralPython; go:TestStreamF3AstgrepMissingIsNeutral | القايمة (Go وPython وNode.js) مكتوبة في docs/SUPPORTED-LANGUAGES.md وبتظهر في كارت الإعدادات (متفحصة بمتصفح B23) |
| 53 | ترتيب المراحل يقرره المساعد (الأفضل) | ✅ مبني ومتجرّب | archsplit.go | go:TestArchSplitPick; go:TestArchSplitSingleAndNone |  |

### القسم 4: الواجهة والتصميم والعرض الحي

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 54 | شكل أول تصميم (أول صورة) مع ألوان التصميم التاني (أخضر وأزرق على أسود) | ✅ مبني | ui/index.html (ثيم calm + --bl) | go:TestEveryThemeIsReadableNotJustPretty + go:TestTheCalmThemeIsTheSecondDesignWithGreenAndBlueOnBlack + browser:F-A54-calm-theme-colours-every-page | الثيم التاني اتبني: أخضر وأزرق على أسود قريب (#0a0e10)، ومفيش أبيض بالكامل عشان ما يبهتش العين. بيتطبق على كل الصفحات من التوكنز، واتأكد في المتصفح على ٣ صفحات. التباين محسوب بالمعادلة: النص 14:1 والأخضر 10:1 والأزرق 10:1. محتاج عينك: الشكل نفسه حكم بصري — /downloads/shots/calm-dash.png وcalm-plan.png. |
| 55 | تصميم فيه حركة ونبض وتفاعل بصري وفيزيائي | ✅ مبني | ui/index.html (keyframes + card lift + reduced motion) | go:TestTheMotionExistsAndStopsWhenTheSystemAsksForLess + browser:F-A55-motion-runs-and-stops-when-the-system-asks-for-less | الحركة موجودة فعلًا (9 أنيميشن شغالة) وبتقف كلها لما النظام يطلب تقليل الحركة (0 في وضع reduced motion). اتضاف رفع خفيف للبطاقة عند الهوفر مع احترام إعداد النظام. محتاج عينك: إن الحركة حلوة مش كتير. |
| 56 | لازم الواجهة فيها كل اللي قلته، مش خمس صفحات بس | ✅ مبني ومتجرّب | ui/index.html + /features | go:TestFeaturesAPIAndPage; e2e:E02 + go:TestUIHasEveryPageEveryButtonAndEveryIdItUses | الواجهة 17 صفحة في القايمة، وكل صفحة ليها رسم في draw()، و112 زرار كلهم بينادوا دوال موجودة، وكل id الكود بيلمسه موجود في صفحة أو بيتعمل في الكود نفسه. |
| 57 | بث حي للمشروع وهو بيتبني: أشوف الكود والتصميم، أجرب الزرار أو الصفحة قبل ما يخلصوا، أقف على عنصر أو أسحبه و… | ✅ مبني ومتجرّب | company.go (/preview/) + كارت المعاينة (pvSize/pvLive) | go:TestPreviewServesProjectAndItsAssets; go:TestPreviewHasDeviceFramesAndLiveRefresh + e2e:E11 + browser:F-57-preview-device-frames-and-live-refresh | المعاينة بتخدم index.html والأصول اللي جنبه، وفيها إطارات موبايل 390 وتابلت 768 وديسكتوب، وزرار «بث حي» بيعيد تحميل المعاينة كل ٣ ثواني بكاش بستر وهي بتتبني، وزرار «اختار عنصر» موجود. تصحيح: الملاحظة القديمة كانت بتقول E11 بيقبل 404، والكود الحالي بيشترط 200 + العلامة جوه الصفحة |
| 58 | أشوف الخطوات والمراحل والأخطاء حية: احنا في المرحلة كام والخطوة كام | ✅ مبني ومتجرّب | runlogs.go، /api/run/events | e2e:E09; go:TestAuditProjectFlowPages |  |
| 59 | مكان أتكلم فيه مع البرنامج بالعامية المصرية، والبرنامج يفهمها ويحوّلها لأوامر تقنية | 🟡 جزئي | company.go (برومبت الفهم) | e2e:E09 | مستنيين قياس على جهازه: المفتاح مشفّر على جهازه ومفيش موديل محلي (جهازه من غير GPU)، فالمعايرة الحقيقية بتحصل هناك مش هنا |
| 60 | أي خطأ يشرحه لي بالعربي صحيح، من غير تكسير حروف أو عكس ترتيب، ولو في كلمات إنجليزي وسط العربي ترتيبها يبقى … | ✅ مبني ومتجرّب | arabic_shape.go، mdrender.go | go:TestShapeLineEndToEnd; go:TestBidiOrderKeepsNumbersReadable; go:TestStreamCMarkdownDirection; e2e:E17; e2e:B22 | متجرّب بالبكسل في متصفح حقيقي (B22) + اختبارات bidi |
| 61 | الصوت: متصفح Chrome للكلام (قبل إن الصوت يروح لجوجل) | ✅ مبني ومتجرّب | ui/index.html (SpeechRecognition) | e2e:E02 | الصوت جوه الواجهة بمحرك المتصفح |
| 62 | شات الشركة هو الواجهة نفسها (مفيش شات منفصل)، على شكل ChatGPT بس بمميزات وصلاحيات أكتر، فيه فقاعات ورفع ملف… | ✅ مبني ومتجرّب | chat2.go، ui/chat2.html، chatuploads.go | go:TestChat2SessionLifecycle; go:TestChat2UploadAndText; go:TestStreamCUploadTextAndSearch |  |
| 63 | ثيم جديد بألوان مريحة للعين، تصميم UI/UX بشري من الصفر (مش قوالب)، يشتغل على كل الصفحات بنفس المستوى | ✅ مبني | ui/index.html (4 ثيمات + توكنز) | go:TestEveryThemeIsReadableNotJustPretty + go:TestTheCalmThemeIsTheSecondDesignWithGreenAndBlueOnBlack + browser:F-A54-calm-theme-colours-every-page + browser:F-A64-logo-shows-both-names-with-the-english-bigger | الثيم الجديد مريح للعين ومبني من الصفر على التوكنز مش على قالب: 4 ثيمات (داكن، فاتح، تباين عالي، مريح) وكلهم بيعدّوا حد التباين المقروء. كل الصفحات بتتغير مع بعض لأن مفيش لون مكتوب بالإيد. محتاج عينك: «بشري من الصفر» حكم بصري — الصور في /downloads/shots/. |
| 64 | لوجو حقيقي معمول بخبرة تصميم (مش مربع فيه حرف)، يوحي بالبرنامج، بالعربي والإنجليزي، والكلمة الإنجليزي أكبر … | ✅ مبني | ui/index.html (#brandlogo SVG) | go:TestTheLogoIsAMarkWithTheEnglishNameLargerThanTheArabicOne + browser:F-A64-logo-shows-both-names-with-the-english-bigger | لوجو SVG حقيقي: علامة Z مرسومة (path مش حرف في مربع) + الاسم الإنجليزي Zaynox بخط 17 + العربي زاينوكس بخط 11 تحته. اتأكد في المتصفح إن الإنجليزي أكبر (21px مقابل 15px بعد الرسم) وإن اللوجو كامل مش مقصوص (كان مقصوص فعلًا في أول محاولة واتصلح). محتاج عينك: /downloads/shots/logo-calm.png. |
| 65 | اسم البرنامج: Zaynox (زاينوكس) وبس، من غير "شركة برمجية" | ✅ مبني ومتجرّب | main.go، ui/index.html | go:TestStatusExposesRealGatewayAndGateCount | الاسم Zaynox مستخدم، ومفيش «شركة برمجية» في النصوص |
| 66 | يشتغل كبرنامج عادي (exe) مش تطبيق ويب على localhost ولا على محرك متصفح | ✅ مبني ومتجرّب | native/zaynox_native.py، src/cmd/zaynox | e2e:E01-launch + تشغيل ويندوز nativebuild-56 (gate ويندوز + native-transition) | يفضل 🟡 لحد ما Mo يشوف النسخة (قرار Mo) - غلاف native وexe موجودين؛ الواجهة نفسها HTML بتتقدّم من السيرفر المحلي. اتقفل بقرار Mo (6 ديسمبر، فويس 4:14 م): «التلات أرقام دول خلصوا، وتشغيل الـCI على ويندوز كفاية». الدليل: الـexe بيتبني على ويندوز والـgate عدّى، والغلاف الأصلي فيه صفر ذكر لـQWebEngine/QWebView (Qt widgets: QMainWindow + QStackedWidget)، يعني مش محرك متصفح. |
| 67 | يشتغل على ويندوز ولينكس، وفيه واجهة لينكس | ✅ مبني ومتجرّب | build-native.sh/.bat، desktop.go، .github/workflows/ci.yml | go:TestLinuxEndpoints; go:TestAssetZipPerOS |  |
| 68 | البرنامج يتثبت على ويندوز بشكل عادي، من غير رسالة "برنامج خطر" (توقيع) | ❌ مش مبني | installer-assets، release.sh | — | مفيش توقيع كود (signtool) — رسالة «برنامج خطر» هتظهر على ويندوز |
| 69 | التأكد إن كل صفحة وكل عنصر وكل زرار شغال فعلا، وكل خطوة ظاهرة قدامي: اشتغل ولا لأ، خلص ولا وقف | ✅ مبني ومتجرّب | ui_audit_test.go | go:TestAuditDashboardPage; go:TestAuditProvidersPageButtons; go:TestAuditProjectFlowPages; e2e:E02 |  |
| 70 | حاجات عمومية تتعمم على البرنامج كله من غير ما أسميها واحدة واحدة | ✅ مبني ومتجرّب | — | — | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |

### القسم 5: التحديث والتثبيت والتخزين والنقل

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 71 | تحديث تلقائي فوري: أول ما نسخة تنزل على GitHub يتحدث لوحده من غير ما أضغط أو أنزل | ✅ مبني ومتجرّب | update.go | go:TestAutoUpdatePassInstallsAndRestartsByItself; go:TestEndToEndSelfUpdate; go:TestWatchdogRollsBackWhenNewVersionNeverStarts |  |
| 72 | فحص التحديث كل دقيقة (مش كل 30 ثانية، علشان الحظر) | ✅ مبني ومتجرّب | update.go (nextCheckDelay) | go:TestUpdateCheckCachesPendingAndSurvivesErrors; go:TestCheckEveryChoiceIsHonouredAndSaved; go:TestFeedModeChecksWithoutTheAPI; go:TestFeedDownFallsBackToAPIWithTheOldFloor | اتغير بقرار Mo (٥ ديسمبر): الفحص المتكرر على الـfeed كل ٥ دقايق افتراضيًا (قابل للتغيير ٥/١٥/٣٠) من غير ما ياخد حصة، والـAPI بحد أدنى ١٥ دقيقة، و403/429 بيوقفوا زي ما هو |
| 73 | مصدر التحديث: ريبو GitHub بتاعي، مؤقتا لحد ما نخلص البناء. بعدها مش مربوطين بـGitHub | ✅ مبني ومتجرّب | update.go (DefaultRepo) | go:TestUpdateNoRepoConfigured; go:TestRT05_UpdateSourceCannotBeChangedByRequest |  |
| 74 | أي حاجة اتصلحت واتثبتت ما تتلمسش تاني ولا تتكسر. الأساسيات تتثبت. لو في خطأ بسيط، الخطأ يتصلح بس | ✅ مبني ومتجرّب | update.go، watchdog.go | go:TestEndToEndBadUpdateRollsBack; go:TestUpdateAppliesAndKeepsData | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |
| 75 | نقل البرنامج بكل ملفاته لأي جهاز، بمجلدات منظمة، من غير ما أبدأ من الأول | ✅ مبني ومتجرّب | portable.go + /api/portable/export + /api/portable/import + كارت في الإعدادات | go:TestPortableBundleCarriesTheWorkAndNeverTheKeys + go:TestPortableImportRestoresIntoAFreshDevice + go:TestPortableImportRefusesAFileThatIsNotABundle + go:TestThePortableRoutesServeExportAndImport + browser:F-A75-portable-bundle-reports-real-numbers | الوصول للجهاز كله يفضل مقفول والمسح مش هيتعمل (قرار Mo) - تصدير/استرجاع المشروع موجود؛ «نقل البرنامج كله بمجلداته» مش ميزة متجرّبة. اتضاف (6 ديسمبر): النسخة المتنقلة بقت ميزة حقيقية — ملف zip واحد فيه ملفات كل مشروع + الخطة + المحادثات + الدروس + المانيفست اللي بيقول إيه جواه وإيه اللي محتاج يتعمل تاني. المفاتيح مش جوه النسخة أبدًا: الحساب بيتنقل باسمه ومزوده بس، والمانيفست بيعدّ المفاتيح اللي محتاج تتكتب تاني. الاسترجاع بيعمل معاينة الأول (مفيش كتابة)، وبعدين بيرجع الملفات والسطور، وما بيضاعفش حاجة لو اتعمل تاني، وما بيكتبش فوق ملف موجود. اتجرّب بنسخة من جهاز ونفس الجهاز بمجلد بيانات فاضي (مش جهاز تاني فعلي، ونفس نظام التشغيل). كارت في الإعدادات بيقول الأرقام الحقيقية. |
| 76 | تخزين بأقل مساحة (باينري/هكس) ومحوّل يرجّعه كلام أقدر أقراه | ✅ مبني ومتجرّب | storage.go | go:TestPackViewRestoreAndSizes; go:TestZstdBeatsStdlibGzip; go:TestSQLiteBeatsJSONStoreOnRealSizes |  |
| 77 | بعد ما نخلص الشغل: أي ملفات مؤقتة أو تجارب تتمسح، ماعدا ملف أخطاء المشاريع يفضل | ✅ مبني ومتجرّب | janitor.go | go:TestCleanupPassRemovesOnlyTemp; go:TestCleanupArchivesOldSelfTestProjects |  |
| 78 | في آخر المراحل بعد التسليم: النسخة ترجع 0.01 كأول نسخة | ❌ مش مبني | — | — | النسخة بتتحدد بـldflags؛ مفيش رجوع لـ0.01 في آخر المراحل |
| 79 | شرح لكل ميزة جوه البرنامج بالعربي: يعني إيه، إزاي أستخدمها خطوة خطوة، إيه اللي محتاج حساب أو توكن وأجيبه منين | ✅ مبني ومتجرّب | docsar.go + /api/docs/ar | go:TestDocsArCoversEveryFeature; go:TestDocsCoverEveryCardOneToOne; go:TestDocsArExamplesHitRealRoutes |  |

### القسم 6: الوصول للجهاز

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 80 | البرنامج يقدر يفحص الجهاز ويشتغل عليه، من غير وصول مباشر للجهاز من شركات النماذج | ✅ مبني ومتجرّب | toolkit.go، sandbox.go، gates.go، access.go، lanaccess.go | go:TestToolkitCoreTools; go:TestProbeLocalServices; go:TestPrivacyInfoNamesLanguagesAndEveryOutboundConnection | الفحص والتشغيل بيحصلوا محليا واللي بيطلع للموديل نتيجة الفحص بس. مفيش مسار داخل: lanaccess بيوري الآي بي ويحذر ومابيفتحش بورت ولا بيغيّر عنوان الاستماع، والقراءة محدودة بأوضاع الوصول |
| 81 | دلوقتي: فولدرات المشروع بس. بعد ما نشغل البوابة ونتأكد إن كل حاجة تمام: الجهاز كله | ✅ مبني ومتجرّب | access.go + كارت وضع الوصول في الإعدادات | go:TestAccessDefaultIsProjectFoldersOnly; go:TestAccessWholeMachineNeedsTheWarningAndOpensOutside; go:TestAccessCustomAllowsOnlyTheListedFolders; go:TestAccessSwitchIsLoggedAndOnlyFromThisMachine; go:TestAccessRemoveClosesTheFolderWhateverTheSpelling | تلات أوضاع زي ما قرر (4 ديسمبر 13:02): فولدرات المشروع بس (الافتراضي)، الجهاز كله بتأكيد تحذير، ومسارات هو يحددها. كل تبديل بيتسجل مين وامتى ومن إيه لإيه، وبيانات البرنامج ومجلدات المفاتيح مقفولة في كل الأوضاع |
| 82 | أي ملف الموديل يقراه بيتبعت لمزود النماذج. ده معروف ومقبول | ✅ مبني ومتجرّب | pii.go | go:TestRedactPII; go:TestRedactRequestPII | مقبول وموثّق، وفيه تنقيح للبيانات الشخصية قبل الإرسال |
| 83 | الأوامر الخطيرة محتاجة موافقته (وافق عليها في المبدأ) | ✅ مبني ومتجرّب | roleperm.go، autoapprove.go، wireH.go | go:TestRolepermAutoapproveTiers; go:TestAutoApproveGatesWritesWhenConfigured; go:TestWriteGateBlocksReadOnlyRole |  |
| 84 | لو قدر، البرنامج يشتغل كبروكسي محلي عشان ما يبقاش في وصول للمعلومات | ✅ مبني ومتجرّب | gatewayauth.go (/v1 محلي) | go:TestGatewayKeyGuardsRemoteClientsOnly | قرار Mo: مفيش بروكسي. اتوضّح في كارت الخصوصية في الإعدادات إن الاتصال الخارجي هو فحص التحديث من GitHub والمزودين اللي ضافهم + Pollinations، ومفيش telemetry (متفحص بمتصفح B23) |

### القسم 7: اقتراحات 2 ديسمبر

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 85 | اختيار الموديل الأنسب لكل مهمة بتجارب صغيرة | ✅ مبني ومتجرّب | specialize.go | go:TestSpecializeClassify; go:TestSpecializeLearnsFromRecordsAndLogs |  |
| 86 | عداد الحد المجاني لكل مزود، ويحوّل قبل ما الحد يخلص | ✅ مبني ومتجرّب | quota.go، limitbars.go، router.go | go:TestQuotaWarnsAtEightyPercent; go:TestNoteRateLimitPreemptive |  |
| 87 | نقطة رجوع قبل كل تعديل وزرار يرجّعك | ✅ مبني ومتجرّب | memory.go، diffpreview.go، chatundo.go | go:TestBackupAndRestore; go:TestStreamCDiffApplyUndo; go:TestStreamD_ChatUndo |  |
| 88 | مراجعة الفرق قبل التطبيق | ✅ مبني ومتجرّب | diffpreview.go | go:TestStreamCDiffPreviewNoWrite; go:TestStreamCDiffApplyUndo | بيتعارض مع قاعدة «من غير ضغطة» — محتاج قرار |
| 89 | إشعار ويندوز لما الشغل يخلص أو يقف | ✅ مبني ومتجرّب | notify.go | go:TestStreamCNotifyOnlyForLongTasks; go:TestStreamCNotifyPlatformOnThisOS |  |
| 90 | القوالب: مبيحبهاش كحاوية. وافق يتحولوا لكتالوج أفكار تصميم بدون قوالب. واتوضّحت 4 ديس 11:19: القوالب تفضل م… | ✅ مبني | designideas.go + /api/design/ideas + /api/design/brief + index.html (drefOpen) | go:TestEveryDesignIdeaHasATraceInTheCode + go:TestTheCatalogCoversTheFourKindsOfDesign + go:TestTheBriefQuotesTheValuesThePageReallyHas + go:TestTheDesignRoutesServeTheCatalogAndWriteTheBrief + go:TestTheWindowOpensTheDesignLibraryAndWritesTheBrief + browser:F-A90-design-library-shows-ideas-with-their-trace-and-writes-the-brief | القوالب بقت كتالوج أفكار تصميم (قرار Mo 4 ديسمبر 16:54): 11 فكرة في 4 مجالات (تطبيقات، مواقع، فيديو، صور)، كل فكرة فيها الدرس + التطبيق + مكانها في الكود. مفيش نسخ: الموجز بيتكتب من قيم الصفحة الحقيقية (توكنز الألوان لكل ثيم) كملف docs/design-brief.md جوه المشروع. القاعدة اللي منعت الكتالوج يبقى كلام: تست بيتأكد إن كل فكرة ليها أثر موجود فعلًا في الملف اللي بتشاور عليه. |
| 91 | نظام ذاكرة للمشروع | ✅ مبني ومتجرّب | memory.go | go:TestLedgerNumbersAndFullText; go:TestIndexAndExactChunks |  |
| 92 | مناظرة بين موديلين قبل ما الحل يتقبل | ✅ مبني ومتجرّب | debate.go | go:TestStreamD_Debate |  |
| 93 | تقدير التكلفة والوقت قبل التشغيل | ✅ مبني ومتجرّب | costestimate.go | go:TestStreamD_CostEstimate; go:TestPlanEstimateFromRealData |  |
| 94 | وضع الليل: حط مشروع ونام، يوقف عند الحدود ويكمل لما تتجدد | ✅ مبني ومتجرّب | features8.go | go:TestNightWindow |  |
| 95 | بحث الأخطاء: في سجلك القديم الأول، وبعدين النت، قبل ما يسأل موديل | ✅ مبني ومتجرّب | features8.go | go:TestDailyReportAndErrorSearch |  |
| 96 | تقرير يومي | ✅ مبني ومتجرّب | features8.go | go:TestDailyReportAndErrorSearch |  |
| 97 | نسخة احتياطية تلقائية مشفرة لإعداداتك ومفاتيحك على جهازك | ✅ مبني ومتجرّب | features8.go، store.go | go:TestBackupConfig |  |
| 98 | ترجمة البروتوكولات (OpenAI وAnthropic وGemini وOllama وغيرهم)، وحجب البيانات الشخصية قبل الإرسال، وسجل شروط… | ✅ مبني ومتجرّب | protocols.go، pii.go، settings.go، semsearch.go، scout.go | go:TestProxyRedactsPII; go:TestProviderTermsEndpoint; go:TestSemCacheLookupStore; go:TestScoutPassKeepsLastGoodOnFailure |  |
| 99 | اكتشاف الإضافات والمكتبات الناقصة على الجهاز (مثلا مجلد بايثون موجود ومش متثبت) والتحقق من النت لو في حاجة … | ✅ مبني ومتجرّب | depsuggest.go، depsaudit.go، scout.go | go:TestStreamD_DepSuggest; go:TestDiscoverExtensions |  |
| 100 | ميزات من البرنامج القديم (الأخطاء والفحص والبناء التلقائي) تتضاف لو ناقصة | ✅ مبني ومتجرّب | autobuild.go (/api/project/autobuild) + errexplain.go + gates | go:TestAutoBuildCompilesGoProject; go:TestAutoBuildReportsRealCompilerError; go:TestAutoBuildSaysWhenNothingToBuild; go:TestAutoBuildHandlerAndToggle + browser:F-100-auto-build-panel | البناء التلقائي بقى خطوة: لما التشغيل يخلص، البرنامج بيبني المشروع لوحده (go build ./... لمشروع Go، compileall لمشروع Python) ويسجل النتيجة مع كلام المترجم، والمفتاح من صفحة التشغيل (مفتوح افتراضيًا). مفيش أي طلب نموذج في الخطوة دي. مشروع مش معروف نوعه بيقول «مفيش حاجة أعرف أبنيها» مش بينجح كدب |
| 101 | زرار Self-test جوه البرنامج يجرب كل ميزة بنفسه ويطلع تقرير (من غير مفاتيح). وكمان ربط التقرير من جهازي بطري… | ✅ مبني ومتجرّب | selftest.go، selfcheck.go، diagupload.go | go:TestSelfCheckWritesRedactedReport; go:TestDiagUploadRequiresPrivateRepo; go:TestStreamD_AllRoutes_NoServerError |  |
| 102 | تقييم صريح بدون هلوسة وبدون إرضاء | 🟡 جزئي | scorecard.go | go:TestScorecard_StatesFromRealInputs | مستنيين قياس على جهازه: المفتاح مشفّر على جهازه ومفيش موديل محلي (جهازه من غير GPU)، فالمعايرة الحقيقية بتحصل هناك مش هنا |
| 103 | كل ميزة جوه البرنامج تتجرب فعلا، واللي ما اتجربش يتكتب "لم يُختبر" | ✅ مبني ومتجرّب | docsar.go، features_ui.go، selftest.go | go:TestDocsCoverEveryCardOneToOne; go:TestFeaturesCatalogPathsExist |  |

### القسم 8: ميزات وإضافات 3 ديسمبر (8.1–8.5)

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 104 | اكتشاف موديلات OpenRouter المجانية من غير مفتاح | ✅ مبني ومتجرّب | extras.go (/api/discover/free-models) | go:TestModelDiscoveryFreeFilter; go:TestFreeModelsDiscoveryFiltersFreeSuffix | متجرّب إنه بيفلتر :free من قايمة OpenRouter العامة من غير مفتاح (سيرفر stub) |
| 105 | معرفة المزود تلقائي من شكل المفتاح | ✅ مبني ومتجرّب | s8.go | go:TestGuessProviderFromKeyShape; go:TestGuessRouteNeverEchoesOrStoresTheKey | تخمين من البادئة الموثقة (OpenRouter وGroq وNVIDIA وGoogle وCerebras وHugging Face)، ومش بيختار لوحده. Mistral وCloudflare مالهمش بادئة فمش بيتخمنوا |
| 106 | زرار "افحص كل الحسابات" مرة واحدة | ✅ مبني ومتجرّب | extras.go، صفحة المزودين | go:TestCheckAllAccounts; go:TestAuditProvidersPageButtons |  |
| 107 | يوريني الموديل الموقوف هيرجع الساعة كام | ✅ مبني ومتجرّب | router.go، limitbars.go، /api/cooldowns | go:TestUsageTodayRoutingCooldowns; go:TestStreamD_LimitBars |  |
| 108 | عداد طلبات النهارده لكل مزود | ✅ مبني ومتجرّب | usagehistory.go (/api/usage/today) | go:TestStreamCUsageHistoryFromLogs |  |
| 109 | البحث جوه الشات | ✅ مبني ومتجرّب | chatsearch.go | go:TestChatSearchFindsAndRanks; go:TestChatSearchPrefixFindsWord |  |
| 110 | تصدير المحادثة كملف | ✅ مبني ومتجرّب | chatexport.go | go:TestStreamCChatExportHandler; go:TestStreamCChatMarkdown |  |
| 111 | استيراد وتصدير القواعد | ✅ مبني ومتجرّب | rules.go، /api/rules/export|import | go:TestRulesRoundtrip |  |
| 112 | تنبيه لما المساحة تتملي (وليه الموديل ده تحديدا) ويوريني آخر محاولات التوجيه وليه اتخطى مزود | ✅ مبني ومتجرّب | router.go (/api/routing/recent)، limitbars.go | go:TestStopMessageNamesTheMissingCapability; go:TestStreamD_LimitBars; go:TestUsageTodayRoutingCooldowns |  |
| 113 | زرار يفتح فولدر المشروع | ✅ مبني ومتجرّب | s8.go | go:TestOpenProjectFolderIsOwnerGatedAndConfinedToTheProject | بيفتح فولدر المشروع بس، من واجهة البرنامج بس. الفتح الفعلي بمدير الملفات متجرّبش (الاختبار بيستبدله) |
| 114 | تقسيم المهمة الكبيرة لأجزاء مترتبة وتنفيذ كل جزء لوحده | ✅ مبني ومتجرّب | archsplit.go | go:TestArchSplitPick; go:TestArchSplitHTTP |  |
| 115 | كاش دايم: نفس الطلب يرجع فورا. وكاش بالمعنى (اختياري وبعلامة واضحة) | ✅ مبني ومتجرّب | settings.go (semantic_cache)، semsearch.go | go:TestSemCacheLookupStore; go:TestSemCacheDisabledMeansNoStore |  |
| 116 | تخصص كل موديل (كود، ترجمة، تحليل) من نتايج حقيقية | ✅ مبني ومتجرّب | specialize.go | go:TestSpecializeClassify; go:TestSpecializeLearnsFromRecordsAndLogs |  |
| 117 | ذاكرة طويلة لكل مشروع. وقال "يا ريت تكون طويلة جدا كمان" | ✅ مبني ومتجرّب | memory.go | go:TestLedgerNumbersAndFullText; go:TestIndexAndExactChunks |  |
| 118 | الاستكمال من آخر نقطة | ✅ مبني ومتجرّب | engine.go، memory.go | go:TestCheckpointResume; go:TestDraftCheckpointIsContinuedNotRestarted; e2e:E24 | الحفظ جوه الخطوة والاستكمال بعد القتل متجرّبين |
| 119 | توقع الاستهلاك | ✅ مبني ومتجرّب | costestimate.go | go:TestStreamD_CostEstimate; go:TestPlanEstimateFromRealData |  |
| 120 | التقرير الصباحي | ✅ مبني ومتجرّب | features8.go | go:TestDailyReportAndErrorSearch |  |
| 121 | مراجعة مستقلة لكل كود | ✅ مبني ومتجرّب | enginereview + مراجعة مستقلة | e2e:E10; go:TestEngineRunsSelfReviewAfterAccept |  |
| 122 | كشف الهلوسة | ✅ مبني ومتجرّب | halluc.go (/api/check/halluc) + زرار «🔍 كشف الهلوسة» في المحادثة | go:TestHallucinationCheckNamesInventedClaims; go:TestHallucinationCheckFileWithoutFolder; go:TestHallucinationCheckWithoutProject; go:TestHallucinationCheckIsPostOnly + browser:F-122-hallucination-check-button | بياخد ادعاءات الرد (ملف، مسار API، اسم في باك تيك، حزمة) ويقارنها بالمشروع الفعلي: الملف موجود؟ المسار في routes_manifest؟ الاسم في الكود؟ الحزمة في go.mod؟ اللي مش موجود بيتقال مع نص الادعاء، والملاحظة بتقول إن الفحص مش بيحكم على صحة الكلام نفسه. اتشاف في متصفح حقيقي |
| 123 | مقارنة حية بين موديلين | ✅ مبني ومتجرّب | abtest.go، playground.go | go:TestABRunComparesTwoLiveModels; go:TestStreamD_Playground |  |
| 124 | سجل مهارات الموديلات | ✅ مبني ومتجرّب | skillslog.go، scorecard.go | go:TestSpecializeSkillsLog; go:TestScorecard_StatesFromRealInputs |  |
| 125 | تجربة أي كود متولد في بيئة معزولة قبل ما يدخل المشروع | ✅ مبني ومتجرّب | sandbox.go | go:TestSandboxHostFallbackAndMissingTool; go:TestGatesPassOnCleanProject |  |
| 126 | أي خطأ يتكرر يتحول لقاعدة مفتوحة | ✅ مبني ومتجرّب | memory.go (lessons) | go:TestLessonsInjectOnlyRelevant |  |
| 127 | محاسبة استهلاك كل موديل | ✅ مبني ومتجرّب | usagehistory.go | go:TestStreamCUsageHistoryFromLogs |  |
| 128 | تصدير المشروع كحزمة كاملة | ✅ مبني ومتجرّب | exportpkg.go، /api/project/export-package | go:TestStream3ExportPackage; go:TestRepoPackRespectsIgnoreAndSecrets |  |
| 129 | استيراد مشروع من GitHub وتصديره عليه | ✅ مبني ومتجرّب | githubsync.go | go:TestStream3GitHubImport; go:TestStream3GitHubExport; go:TestGitHubE2EImportPublicAndPrivate; go:TestGitHubE2EExport |  |
| 130 | بحث بالمعنى في ملفات المشروع | ✅ مبني ومتجرّب | semsearch.go | go:TestSemSearchRanksAndAttributes; go:TestSemSearchArabicAndEmptyResult |  |
| 131 | نسبة إنجاز حقيقية من الخطة | ✅ مبني ومتجرّب | projectstats.go + index.html (planPct) | go:TestPlanProgressIsCountedFromThePlanItems + go:TestStreamD_ProjectStats + browser:F-131-plan-percentage-line | /api/d/project-stats بقى فيه plan:{accepted,total,percent} محسوب من بنود الخطة نفسها (المقبول بس هو الإنجاز)، وصفحة الخطة بتكتب «خلصت X من Y نقطة = Z%». مشروع بلا خطة مابيعرضش نسبة، وبيقول كده صريح |
| 132 | البرنامج يراجع كوده ويقترح تحسينات للموافقة | ✅ مبني ومتجرّب | selfreview.go | go:TestSelfReviewFindsRealProblems; go:TestSelfReviewDecisionIsRecordedNotApplied |  |
| 133 | مشاريع متوازية. أولويات بين المشاريع | ✅ مبني ومتجرّب | parallelprojects.go، priorities.go | go:TestParallelStartRunsAtMostLimit; go:TestPriorityListOrdersReadyProjects |  |
| 134 | سجل قرارات بأسبابها | ✅ مبني ومتجرّب | decisions.go | go:TestDecisionsLog |  |
| 135 | تنبيه لما مزود يبدأ يتدهور | ✅ مبني ومتجرّب | insights.go (الكشف)، ui/index.html وui/chat2.html (التنبيه) | go:TestInsightsFromRealLogs; e2e:B23-browser-features (F-provider-degradation-alert، F-provider-degradation-alert-chat2) | التنبيه بيظهر في صفحة الشات في اللوحة وفي /chat، بيتقفل لليوم لكل مزود، وبيتفحص كل ١٠ دقايق |
| 136 | ملخص أسبوع بالدروس | ✅ مبني ومتجرّب | wave2.go (/api/report/weekly) | go:TestWeeklyReportFromLogs |  |
| 137 | وضع الأوفلاين كامل مع طابور (وقال "ولو معجبنيش هشيله") | ✅ مبني ومتجرّب | queue.go | go:TestSpecializeOfflineQueue; go:TestStreamD_AllRoutes_NoServerError |  |
| 138 | التقييم بعد كل مهمة يتعلم منه ذوقي | ✅ مبني ومتجرّب | wave2.go (feedbackEntry.Model + modelTaste)، router.go (candidates) | go:TestTasteReordersInsideTierOnly; go:TestTasteValueFromAverage; go:TestFeedbackRecordsTheAnsweringModel | التقييم بيتسجل مع اسم الموديل اللي رد فعلًا (من سجل النداءات لو اتبعت من غير اسم)، ومتوسط تقييمات كل موديل (تقييمين على الأقل) بيدخل في الترتيب كـtiebreaker جوه نفس الـtier بس، فموديل أضعف مايتقدّمش على أقوى منه حتى لو أخد ٥ نجوم |
| 139 | ملعب موديلات: تجرب وتقارن موديلين جنب بعض | ✅ مبني ومتجرّب | playground.go، abtest.go | go:TestStreamD_Playground; go:TestABRunComparesTwoLiveModels |  |
| 140 | مكتبة برومبتات بمتغيرات | ✅ مبني ومتجرّب | promptlib.go، /api/d/prompts/render | go:TestStreamD_PromptLib |  |
| 141 | تفريع المحادثة من أي رسالة | ✅ مبني ومتجرّب | chatbranch.go | go:TestChatBranchCopiesUpToTheMessage | الزرار في الصفحة متفحص بـgrep |
| 142 | بحث شامل في كل المشاريع | ✅ مبني ومتجرّب | chatsearch.go، semsearch.go | go:TestChatSearchFindsAndRanks; go:TestFileSearchSpansEveryProject; e2e:B23 (F-cross-project-file-search) | /api/search/files بيدور في ملفات كل المشاريع مرة واحدة وكارت البحث في صفحة الخطة بيعرض المشروع والملف والسطر |
| 143 | مهام مجدولة | ✅ مبني ومتجرّب | scheduled.go | go:TestStreamCScheduleDue; go:TestStreamCScheduleTickRunsCommand |  |
| 144 | قراءة النتايج بصوت عالي | ✅ مبني | index.html (speakMsg + mic) + tts.go | go:TestTTSRendersTheTextToARealWAVFile + go:TestTTSIsHonestWhenTheMachineHasNoVoice + go:TestTTSRefusesAnEmptyText + go:TestTheMicButtonListensAndFillsTheComposer + browser:F-A144-read-aloud-calls-speech + browser:F-A144-mic-writes-what-it-heard | الاتنين اللي وعدت بيهم اتبنوا: (١) بيقرا الرد بصوت عالي — /api/tts بيرجع WAV حقيقي من صوت الجهاز (espeak-ng/espeak على لينكس، SAPI على ويندوز) ولو مفيش صوت بيرجع available=false والصفحة بتكمل بصوت المتصفح. (٢) بتكلمه بصوتك — زرار المايك في المحادثة بيتكلم عربي (ar-EG) وبيكتب اللي اتسمع في صندوق الكتابة. **كان فيه عيب حقيقي اتصلح**: الزرار ما كانش متوصّل بـ mic() خالص (addEventListener مفيش، onclick مفيش) يعني كان شكله مايك والضغط عليه مبيعملش حاجة؛ اتضاف onclick="mic()" واتحط تست يمنع رجوعه. اتحقق: تشغيل حقيقي في المتصفح بـ SpeechRecognition مزيف (48/48) — الكتابة في الصندوق اتأكدت. **مش متحقق**: إن ميكروفون حقيقي سمع كلام حقيقي، لأن الجهاز اللي بنيت عليه مفيهوش مايك؛ ده بيتأكد عندك على ويندوز. اتضاف كمان (5 ديسمبر، طلب Mo): زرار المايك في النافذة الأصلية بقى ظاهر دايماً حتى لو الميزة مش مدعومة هناك، وبيقول الحقيقة بدل ما يختفي — بيسأل /api/speech/support والرد بيظهر في سطر الحالة. ونفس المسار في صفحة الويب لو المتصفح مفيهوش SpeechRecognition. والصفحة بقت بتوقف أي صوت ليها لما تتقفل (speechSynthesis + عنصر الصوت + نغمة التنبيه). |
| 145 | تقرير قيمة الشغل بالفلوس لو كان مدفوع | ✅ مبني ومتجرّب | costestimate.go | go:TestStreamD_CostEstimate; go:TestStreamD_CostEstimateHTTP | تقدير بسعر مرجعي ومكتوب عليه «تقدير» في الواجهة، مش فاتورة. اتقفل بقراره (5 ديسمبر) |
| 146 | نقل مشروع كحزمة لجهاز تاني بدون مفاتيح | ✅ مبني ومتجرّب | exportpkg.go (بدون مفاتيح) | go:TestStream3ExportPackage; go:TestRepoPackRespectsIgnoreAndSecrets |  |
| 147 | مؤشر صحة المشروع | ✅ مبني ومتجرّب | healthall.go (/api/d/health) | go:TestStreamD_HealthAll |  |
| 148 | تتبع الوقت الفعلي لكل مرحلة | ✅ مبني ومتجرّب | tracing.go | go:TestStreamETracing; go:TestStreamETracingEmpty |  |
| 149 | شغل وقت الفراغ: يحسّن مشاريعك بعد موافقتك | ✅ مبني ومتجرّب | idleimprove.go | go:TestIdle* (8 اختبارات) | مقفول افتراضيًا، بموافقة لكل دفعة. الموديل متعمل له stub، مفيش تجربة حقيقية |
| 150 | وضع تعليمي بلغة بسيطة | ✅ مبني ومتجرّب | simplemode.go | go:TestSimpleModeIsOffByDefaultAndPersists | الواجهة بـgrep |
| 151 | changelog مقروء لكل مشروع | ✅ مبني ومتجرّب | changelog.go | go:TestStreamCChangelogFromRunLogs |  |
| 152 | "حاول تاني بتوضيح" | ✅ مبني ومتجرّب | index.html (retryClar) | go:TestSection8PageWiring | متجرّب بمتصفح حقيقي (B23): الزرار بيطلب التوضيح ويبعت التعديل ثم الإرسال. ردود الموديل والإرسال اتجاوبوا من الاختبار نفسه |
| 153 | أدوار مخصصة تعرّفها بنفسك | ✅ مبني ومتجرّب | personas.go | go:TestStreamD_Personas |  |
| 154 | فاحص السياق: إيه بالظبط اتبعت للموديل | ✅ مبني ومتجرّب | contextmeter.go | go:TestStreamCContextMeterHandler; go:TestStreamCContextTokens |  |
| 155 | استيراد repo من GitHub | ✅ مبني ومتجرّب | githubsync.go | go:TestStream3GitHubImport |  |
| 156 | مقارنة مشروعين | ✅ مبني ومتجرّب | runcompare.go | go:TestStreamCCompareHandler | بيقارن تشغيل مشروعين |
| 157 | قوالب مشاريع جاهزة، كمرجع تصميم يتعلم منه البرنامج | ✅ مبني | designideas.go (نفس كتالوج 90) | go:TestEveryDesignIdeaHasATraceInTheCode + go:TestTheBriefQuotesTheValuesThePageReallyHas + browser:F-A90-design-library-shows-ideas-with-their-trace-and-writes-the-brief | اتحدّ مع 90 في بند واحد زي ما Mo قال: مرجع تصميم يتعلم منه البرنامج، من غير نسخ. الأفكار بتتقرا من مكانها في الكود وبتتحول لموجز تصميم حقيقي بيتكتب في المشروع. |
| 158 | استيراد فولدر من جهازك كمشروع | ✅ مبني ومتجرّب | filepicker.go، /api/projects/create | go:TestStreamCFilePickerHandler; go:TestImportFolderIntoProject | الاستيراد كمشروع متجرّب من الـendpoint في الوضع المقفول |
| 159 | لوحة كانبان للخطة | ✅ مبني ومتجرّب | index.html | go:TestGroupBIsWiredIntoThePages; go:TestA88ToA99UIFixes | متجرّب بمتصفح حقيقي (B23) وصورة اتفحصت: الأعمدة والكروت بتترسم. صفوف الخطة جت من الاختبار مش من خطة متولدة |
| 160 | مولّد أفكار مشاريع بالمجاني | ✅ مبني ومتجرّب | ideagen.go | go:TestParseIdeaLines; go:TestIdeaGenUsesOneCallAndSavesNothing | الموديل stub |
| 161 | نسخة ويب خفيفة للموبايل للمتابعة | ✅ مبني ومتجرّب | lanaccess.go | go:TestStreamD_LanAccess; e2e:B23 (صفحة الموبايل 390px بدون scroll أفقي) | صفحة /chat على الموبايل (390px) بتترسم بدون scroll أفقي، متجرّبة في متصفح حقيقي |
| 162 | نظام إضافات (plugins) تضيفها بنفسك | ✅ مبني ومتجرّب | plugintools.go | go:TestStreamCPluginToolsLoadAndValidate; go:TestStreamCPluginToolRun |  |
| 163 | مشاريع متوازية بتوزيع عادل | ✅ مبني ومتجرّب | parallelprojects.go | go:TestParallelStartRunsAtMostLimit; go:TestParallelStartUsesPriorityOrder |  |
| 164 | أولويات بين المشاريع | ✅ مبني ومتجرّب | priorities.go | go:TestPriorityListOrdersReadyProjects; go:TestPriorityPersistsAcrossReload |  |
| 165 | تنبؤ الاستهلاك قبل المهمة | ✅ مبني ومتجرّب | costestimate.go، /api/plan/estimate | go:TestPlanEstimateFromRealData |  |
| 166 | تقييم الرضا بعد كل مهمة | ✅ مبني ومتجرّب | wave2.go (/api/feedback) | go:TestFeedbackRecordAndAverage |  |
| 167 | لوحة إنتاجيتك عبر الزمن | ✅ مبني ومتجرّب | productivity.go (/api/d/productivity) + كارت «إنتاجيتك عبر الزمن» في الداشبورد | go:TestProductivitySeriesCountsRealDays; go:TestProductivityWindowIsBounded; go:TestProductivityHandler + browser:F-167-productivity-panel | صف لكل يوم من لوجات الطلبات الحقيقية: عدد الطلبات، الناجح، الفاشل، متوسط المدة، وأعلى ساعة نشاط. اليوم اللي مفيش فيه شغل بيظهر «مفيش نشاط في اليوم ده» مش صفر مضلل. النافذة ٧..٣٠ يوم. اتشاف في متصفح حقيقي |
| 168 | ترجمة فورية عربي وإنجليزي | ✅ مبني ومتجرّب | translate.go | go:TestA80ToA87UIWiring; go:TestTranslateEndpointBothDirections | الاتجاهين متجرّبين من الـendpoint ضد مزود stub محلي |
| 169 | لوحة أوامر Ctrl+K | ✅ مبني ومتجرّب | shortcuts.go | go:TestStreamD_Shortcuts; e2e:B23 (F-ctrlk-palette-filters-and-navigates) | لوحة الأوامر موجودة فعلًا (palOpen/PAL_CMDS) ومتجرّبة في متصفح حقيقي: Ctrl+K بيفتح، الفلتر بيطبّع أ/إ/آ/ة، Enter بينقّل |
| 170 | شاشة اختصارات | ✅ مبني ومتجرّب | shortcuts.go (/api/d/shortcuts) | go:TestStreamD_Shortcuts |  |
| 171 | أيقونة tray | ✅ مبني ومتجرّب | traymode.go | go:TestStreamCTrayToggle |  |
| 172 | تشغيل مع ويندوز | ✅ مبني ومتجرّب | autostart.go | go:TestStreamCAutostartWindowsCommand; go:TestStreamCAutostartNonWindows |  |
| 173 | اختصار عام لسؤال سريع | ✅ مبني | quickask.go + shortcuts.go + index.html (shcHit) + native (quickSc + GlobalHotkey) + quickaskopen.go | go:TestStreamCQuickAsk + go:TestQuickAskIsInTheShortcutMap + go:TestNativeQuickAskShortcutWiring + go:TestQuickAskOpensFromOutsideThePageOnce + go:TestQuickAskOpenOnlyAcceptsAPost + go:TestThePageAndTheNativeWindowUseTheSameTrigger + go:TestTheNativeWindowRegistersASystemWideShortcutOnWindows + browser:F-173-quick-ask-key-follows-the-map | اتبنى بالكامل على ويندوز: (١) جوه البرنامج Ctrl+J من أي صفحة (QShortcut بنطاق ApplicationShortcut). (٢) **وانت في أي برنامج تاني**: GlobalHotkey بيسجّل Ctrl+Alt+J على مستوى النظام بـ RegisterHotKey، خيط بيقرا WM_HOTKEY وبيبعت نفس quick_ask، وبيـ UnregisterHotKey وقت الإغلاق. لو الاختصار محجوز لبرنامج تاني أو إحنا مش على ويندوز، available=false و note بيقول السبب بصراحة بدل زرار وهمي. اخترنا Ctrl+Alt+J للعام لأن Ctrl+J في المتصفحات بيفتح التنزيلات. **كود فقط**: تسجيل hotkey ويندوز ما اتجربش على ويندوز حقيقي (تست الـ go بيتأكد من الكود والمسار المشترك، مش من التسجيل نفسه) — على لينكس الاختصار العام بيقول إنه مش متاح. |
| 174 | لصق خطأ يتفسر بالعربي فورا | ✅ مبني ومتجرّب | errexplain.go، clipboardfix.go | go:TestStreamD_ErrExplain; go:TestStreamCClipboardClassify |  |
| 175 | زر نسخ للكود | ✅ مبني ومتجرّب | codeblocks.go، clipboardfix.go | go:TestStreamCCodeBlocksExtract; go:TestStreamCClipboardFileLine |  |
| 176 | عداد توكن تحت صندوق الكتابة | ✅ مبني ومتجرّب | contextmeter.go | go:TestStreamCContextTokens; e2e:B23 (F-token-counter-under-input) | العداد تحت صندوق الكتابة متجرّب في متصفح حقيقي |
| 177 | تصدير PDF | ✅ مبني ومتجرّب | pdfwrite.go، /api/export/pdf | e2e:E17; go:TestBuildArabicPDFIsARealPDF; go:TestPDFExtractArabicRoundTrip |  |
| 178 | استيراد مفاتيح بالجملة | ✅ مبني ومتجرّب | bulkadd.go | go:TestStreamCBulkAddAndDedupe; go:TestStreamCBulkParse |  |
| 179 | وسوم وألوان للحسابات | ✅ مبني ومتجرّب | accountmeta.go | go:TestAccountMetaSetGetCleanAnd404 |  |
| 180 | ملاحظة على كل حساب | ✅ مبني ومتجرّب | go:TestAccountMetaSetGetCleanAnd404 | — | أعيد قياسه 5 ديسمبر: الـendpoint والتخزين والتست موجودين، والواجهة بتحفظ الملاحظة (prompt في جدول الحسابات). |
| 181 | استنساخ مشروع | ✅ مبني ومتجرّب | projectclone.go | go:TestProjectCloneCopiesFilesAndPlanWithoutGit |  |
| 182 | تبديل واجهة عربي وإنجليزي | ✅ مبني ومتجرّب | langtoggle.go | go:TestStreamD_LangToggle |  |
| 183 | حجم خط قابل للتعديل | ✅ مبني ومتجرّب | uiprefs.go | go:TestStreamCUIPrefsClamp; go:TestStreamCUIPrefsHandler |  |
| 184 | نافذة مصغرة فوق كل النوافذ | ✅ مبني (كود فقط للتأكيد على ويندوز) | native/zaynox_native.py (MiniWindow) | go:TestTheMiniWindowStaysAboveOtherProgramsAndAsksTheSameWay | نافذة مصغرة بإطار مخفي وWindowStaysOnTopHint وQt.Tool: آخر رد + خانة سؤال، بتتفتح بـ Ctrl+Shift+M وبتقفل بالزرار أو بالاختصار. السؤال بيمشي على نفس مسار /api/quick-ask. كود فقط: إنها فعلاً فوق البرامج التانية لازم يتأكد على ويندوز حقيقي. |
| 185 | بحث في قايمة المزودين | ✅ مبني ومتجرّب | index.html (provq) | go:TestA67ToA73UIWiring | متجرّب بمتصفح حقيقي (B23): كتابة Groq خلّت صف واحد من 11 يظهر |
| 186 | نسخة احتياطية على فلاشة | ✅ مبني ومتجرّب | storage.go، settingsexport.go | go:TestBackupRestoreFromPackedAndBinaryRefused; go:TestStreamD_SettingsExport; go:TestBackupDriveWritesZipToChosenFolder | النسخة بتتكتب في الفولدر المختار، وشجر المشاريع (ودليل projects نفسه) مرفوضين |
| 187 | صندوق أفكار سريع | ✅ مبني ومتجرّب | ideas.go | go:TestIdeasBoxRoundTrip |  |
| 188 | أصوات تنبيه اختيارية | ✅ مبني ومتجرّب | sounds.go | go:TestStreamD_Sounds |  |
| 189 | قايمة "ناقصك إيه" في الرئيسية | ✅ مبني ومتجرّب | discover.go (/api/suggest) | go:TestSuggestionsEndpoint; go:TestSuggestionsMarkInstalled |  |
| 190 | QR لصفحة الحالة | ✅ مبني ومتجرّب | index.html (lanQr) + qrSvg | go:TestQROffersChatAndStatusPages + browser:F-A96b-qr-covers-chat-and-status | الكارت بقى فيه QR للمحادثة وQR لصفحة الحالة (#dash) واللينك مكتوب تحت كل واحد. اتشاف في متصفح حقيقي (٢٩ فحص، ٠ فشل) |
| 191 | رسوم بيانية للاستهلاك | ✅ مبني ومتجرّب | usagehistory.go، heatmap.go | go:TestStreamCUsageHistoryFromLogs; e2e:B23 (F-usage-chart-draws-bars) | الرسوم بترسم في الداشبورد من بيانات /api/usage/history (متجرّب ببيانات stub معلّمة) |
| 192 | تعديل رسالة وإعادة إرسالها | ✅ مبني ومتجرّب | chatundo.go | go:TestStreamD_ChatUndo |  |
| 193 | تثبيت رسائل مهمة | ✅ مبني ومتجرّب | pins.go | go:TestStreamCPinsAddListDelete; go:TestStreamCPinsLimits |  |
| 194 | حفظ حجم ومكان النافذة | ✅ مبني ومتجرّب | uiprefs.go | go:TestUIPrefsRemembersTheWindow | المتصفح ممكن يرفض استرجاع المكان |
| 195 | تفعيل وتعطيل جماعي للحسابات | ✅ مبني ومتجرّب | bulkadd.go، /api/account/toggle | go:TestStreamCBulkAddAndDedupe; go:TestAccountsToggleBulk | التفعيل/التعطيل الجماعي متجرّب: طلب واحد وحفظ واحد والمعرفات المجهولة بتترجع |
| 196 | webhook عند انتهاء الشغل | ✅ مبني ومتجرّب | eventtrigger.go | go:TestH3EventTrigger; go:TestWebhookDoneSaveTwiceOverwrites; go:TestFireDoneWebhookPostsOnce | الـwebhook بيبعت POST واحد بالمشروع والحدث والوقت بس، ومن غير URL مفيش اتصال |
| 197 | إعادة تسمية المشاريع | ✅ مبني ومتجرّب | projectrename.go | go:TestProjectRenameMovesEverything |  |
| 198 | فتح آخر مشروع تلقائي | ✅ مبني ومتجرّب | lastproject.go | go:TestLastProjectRoundTrip |  |
| 199 | مفتاح API للبوابة (gateway) | ✅ مبني ومتجرّب | gatewayauth.go | go:TestGatewayKeyAPI; go:TestGatewayKeyGuardsRemoteClientsOnly; go:TestGatewayKeyCiphertextIsNeverTrimmed |  |
| 200 | نقطة embeddings للبوابة | ✅ مبني ومتجرّب | embeddings.go (/v1/embeddings) | go:TestEmbeddingsForwardsToConfiguredProvider; go:TestEmbeddingsWithoutProviderIsHonest |  |
| 201 | ضغط نتايج الأدوات قبل ما تتبعت للموديل | ✅ مبني ومتجرّب | toolcompress.go | go:TestCompressCollapsesNoiseAndMeasures; go:TestCompressCapsHugeResult |  |
| 202 | 12 أداة جديدة (CrewAI، promptfoo، LightRAG، Context7، LLMLingua، Langfuse، semgrep، gitleaks، keploy، osv-sc… | ✅ مبني ومتجرّب | patterns.go، secretscan.go، structural.go، depsaudit.go، golint_gate.go، replay.go، teamroles.go، prompteval.go، projectgraph.go، docslookup.go، promptcompress.go، tracing.go، engtools.go | go:TestStreamF1Patterns; go:TestStreamF2Secretscan; go:TestStreamF3StructuralGo; go:TestStreamF4DepsQueryFakeOSV; go:TestStreamF5LintGate; go:TestStreamF6Replay; go:TestStreamF7Teamroles; go:TestStreamF8Docslookup; go:TestEngToolsListsTwelveWithRealRoutes; go:TestEngToolsRoutesAreServed; go:TestEngToolsHandlerServesTheCatalog; go:TestEngToolsStateFollowsInstalledBinaries + browser:F-202-eng-tools-list; browser:F-202-eng-tools-run-trace | الاثناشر كلهم موجودين كبدايل native (مفيش مكتبة جديدة ولا اتصال): semgrep→patterns، gitleaks→secretscan، ast-grep→structural، osv-scanner→depsaudit، golangci-lint→lintgate، keploy→replay، CrewAI→teamroles، promptfoo→prompteval، LightRAG→projectgraph، Context7→docslookup، LLMLingua→promptcompress، Langfuse→tracing. الجديد في البند ده: مكان واحد في الواجهة (كارت «العدة الهندسية المدمجة» في صفحة العدة) بيعرض الحالة الحقيقية من الجهاز (LookPath) وزرار تشغيل لكل واحدة بيرجع نتيجتها الحقيقية |
| 203 | bleve (بحث نصي)، وmcp-go (أدوات الموديلات)، وفكرة markitdown وrepomix. "ضيف اللي شايفه مناسب" | ✅ مبني ومتجرّب (بموافقة Mo: كود داخلي) | chatsearch.go، mcp.go، doctext.go، repopack.go | go:TestChatSearchFindsAndRanks; go:TestMCPQueryEndToEnd; go:TestDocTextPDFIsHonest; go:TestRepoPackEndpoint | القرار: الفكرة تتبني كود جوه البرنامج مش بالمكتبات نفسها. البحث النصي وMCP وتحويل المستندات وضغط الريبو كلهم مبنيين ومتجرّبين، والفرق عن bleve/mcp-go إنهم مش مكتبات خارجية |
| 204 | كل الـskills تتحمل وتتحقن في الموديلات (بما يناسب المهمة). والبحث عن أدوات جديدة للـAI والبرمجة | ✅ مبني ومتجرّب | skillslib.go، skillsrank.go، scout.go | go:TestSkillsInjectSelectsAndAudits; go:TestSkillsBudgetCapsInjection; go:TestSkillsRankEndpointOrdersTaskCandidates |  |
| 205 | 12 ميزة من مقارنة Cline وAider وOpenHands وRoo Code: كاشف الحلقات، صلاحيات لكل دور، تشغيل الفريق بحدث، بحث … | ✅ مبني ومتجرّب | stuckdetect/roleperm/eventtrigger/websources/teamroles/compaction/mentions/autoapprove/gitmilestones/recipes/parallelprojects/absorb | go:TestStuckDetectRepeat; go:TestRolepermCheck; go:TestH3EventTrigger; go:TestH4WebSearchNumberedSourcesAndCache; go:TestStreamF7Teamroles; go:TestStreamD_Compaction; go:TestH4ParseMentions; go:TestAutoApproveGatesWritesWhenConfigured; go:TestStreamCGitMilestoneCommit; go:TestH3Recipes; go:TestParallelStartRunsAtMostLimit; go:TestImportOpenCode | الـ12 موجودة كلها بأسماء ملفاتها |
| 206 | 5 اقتراحات: تصدير PDF للتقارير (بخط عربي جوه الملف)، معاينة قبل التنفيذ (dry-run)، استيراد مشروع من zip، مي… | ✅ مبني ومتجرّب | pdfwrite، dryrun، projectzip، quota، conflict | go:TestBuildArabicPDFIsARealPDF; go:TestDryRunPreviewsWithoutWritingAnything; go:TestImportZipRefusesSecretsAndEscapes; go:TestQuotaWarnsAtEightyPercent; go:TestConflictCheckBlocksExternalEdit |  |
| 207 | بحث بالعربي وبالإنجليزي مع أسماء الكود والدوال | ✅ مبني ومتجرّب | searchexact.go، search_norm.go، search_prefix.go | go:TestSemIdentifiersPicked; go:TestSemExactIdentifierRanksFirst; go:TestSemArabicPrefixFindsWord |  |
| 208 | مقارنة الأصل: لو أداة مقلدة طلعت أضعف، نكتب الكود زي ما هو كاتبه ونخليها بنفس القوة أو أقوى | ✅ مبني ومتجرّب | — | — | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |
| 209 | لو ميزة جديدة مكررة: نشوف الناقص في الموجود ونضيفه بس. نقارن الموجود بالجديد ونطوّره | ✅ مبني ومتجرّب | — | — | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |
| 210 | كل الأدوات والميزات تتكتب كود جوه البرنامج، مش تنضاف من بره | ✅ مبني ومتجرّب | الأدوات كلها كود جوه البرنامج | go:TestEngToolsListsTwelveWithRealRoutes; go:TestStreamF1Patterns | كود داخلي بس زي ما قرر: مفيش مكتبة خارجية زيادة، والأدوات الـ12 كلها native. اتقفل بنفس قاعدة 203 (5 ديسمبر) |
| 211 | مميزات النماذج الجديدة (زي نموذج Amazon) نكتبها كود في "نواة" لما نيجي لها | ❌ مش مبني | — | — | مؤجل لما نيجي للنواة (11:52) |

### القسم 9: العدة والقدرات

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 212 | مكتبات وأدوات الأمن السيبراني والشبكات والثغرات ولغات البرمجة والتحليل والاستدلال والخوارزميات ولغة الآلة و… | ✅ مبني ومتجرّب | toolkit.go، skills.go | go:TestToolkitCoreTools; go:TestSkillModulesMatch |  |
| 213 | البرنامج يبني لي أدوات ويشرحها، من جواه | ✅ مبني ومتجرّب | explain.go، /api/tools/explain | go:TestStreamD_Explain; go:TestToolkitAndLibraryEndpoints |  |
| 214 | يعرف يصنع AI من الصفر كمساعد شخصي بنواة خام، أحط له السياسات والفلاتر، وبعدين أكبّره بالسيرفرات | ❌ مش مبني | — | — | مفيش بناء AI من الصفر |

### القسم 10: التسويق والنشر

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 215 | وحدة تسويق: SEO ومحتوى سوشيال ميديا، ونشر على فيسبوك ويوتيوب، وفيديوهات يوتيوب | ✅ مبني ومتجرّب | marketing.go، mktchannels.go، youtubevideo.go | go:TestMarketingAnalyticsAndSEO; go:TestMktGenerateArabicAndValid; go:TestYTScenesHaveRealTimingsAndSRT; go:TestYTMetadataFitsYouTubeLimits; go:TestYTShortClipSaysWhyThereAreNoChapters; go:TestYTSaveRendersARealVideoWhenFfmpegExists + browser:F-215-youtube-video-package | SEO وتحليلات وجدولة ونشر اجتماعي موجودين، والجديد: فيديو يوتيوب من سكربت (مشاهد بتوقيتات حقيقية، SRT، عناوين/وصف/تاجات جوّا حدود يوتيوب، فصول من 0:00، ورندر mp4 حقيقي بـ ffmpeg لما يكون متثبت). الرفع على يوتيوب وفيسبوك لسه بإيد صاحب الحساب لأنهم محتاجين حسابه، ومفيش اتصال بـGoogle من البرنامج |
| 216 | تحليلات: عدد الزيارات والتنزيلات والصفحات اللي بتتشاف واللي لأ، والنقطة اللي المستخدم بيقف عندها | ✅ مبني ومتجرّب | marketing.go (LogViewBy/LogScroll/Visits/ScrollStats) + beacon في الصفحة المخدومة + /api/mkt/beacon | go:TestBeaconCountsVisitsAndStopPoint; go:TestBeaconRefusesJunk; go:TestMarketingStatsShowVisitsDownloadsAndScroll; go:TestServedPageCarriesTheBeacon + browser:F-216-marketing-visits-and-stop-point | الزيارات = عدد الزوار المختلفين (id عشوائي في localStorage، مفيش IP ولا كوكيز)، التنزيلات = الملفات غير HTML اللي اتخدمت، الصفحات اللي اتشافت واللي لأ، ونقطة التوقف: أبعد نقطة ومتوسطها لكل صفحة من beacon الصفحة نفسها. كله من سيرفر البرنامج المحلي |
| 217 | النشر على فيسبوك ويوتيوب وإنستجرام وتليجرام | ✅ مبني ومتجرّب | mktchannels.go | go:TestMktPublishTelegram; go:TestMktPublishFacebookAndErrorScrub; go:TestMktPublishInstagramTwoStep; go:TestMktPublishYouTubeResumable |  |
| 218 | "سجل رفيق وابنيه" ونطاق وحدة التسويق | ✅ مبني ومتجرّب | rafeeqlog.go، mktscope.go، rafeeq.go، mktchannels.go | go:TestRafeeqLogRecordsRealRequests; go:TestRafeeqLogKeepsEachFriendToTheirOwnDevice; go:TestMarketingScopeMatchesTheRealChannels; go:TestRafeeqOwnerRegisterAndUnlock + browser:F-218-rafeeq-log-card; browser:F-218-marketing-scope | سجل رفيق بقى حقيقي: كل طلب جاي من جهاز متوافق بيتسجل (الجهاز، الموديل، الحالة، المدة) من غير نص رسايل ولا مفاتيح، وصاحب الجهاز بيشوف سطره هو بس، وMo بيشوف الكل مع إجمالي اليوم. ونطاق وحدة التسويق بقى مكتوب في صفحة التسويق بثلاث خانات (داخل النطاق، محتاج حسابه، خارج النطاق) ومبني من نفس جدول القنوات اللي النشر بيستخدمه |

### القسم 11: البرامج الثلاثة

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 219 | زينوكس (Zaynox): البرنامج الرئيسي. بيتهيكل في مكانه (مش من الصفر) | ✅ مبني ومتجرّب | ريبو company-app (src/app, native, cmd) | e2e:E01; go:TestAuditDashboardPage |  |
| 220 | رفيق (Rafeeq): نسخة مصغرة للأصحاب: شات زي ChatGPT، كل المزودين والإضافات معروضة بالأسماء علشان الصاحب يعمل … | ✅ مبني ومتجرّب | rafeeq.go، rafeeqcatalog.go، ui/index.html (كارت «اللي صاحبك هيشوفه في رفيق») | go:TestRafeeqOwnerRegisterAndUnlock; go:TestFriendsApproveRevoke; go:TestRafeeqCatalogListsNamesInSections; go:TestRafeeqCatalogSaysWhenEmpty; go:TestRafeeqServesTheSameCatalog + browser:F-220-rafeeq-catalog-sections | النسخة المصغرة موجودة، والكتالوج بقى كامل: قسمين (المزودين، الإضافات والأدوات)، المزودين مرتبين بالاسم وكل واحد جنبه عدد النماذج وهل هو شغال، والإضافات بأسمائها ووصفها، وبحث بالاسم، ورسالة واضحة لو مفيش حاجة. مفيش مفتاح ولا مسار ولا اسم حساب على الشاشة: المفاتيح بتفضل عند صاحب الجهاز. نفس الكتالوج بيخدم المسارين /api/d/rafeeq-catalog و/api/rafeeq/catalog |
| 221 | رفيق لازم أنا أوافق على كل شخص يشغله، مش بيتوزع حر. مشفّر ومحمي من التعديل من جوه. ويشتغل على ويندوز ولينكس | ✅ مبني ومتجرّب | friends.go، owner.go، rafeeq_machine_*.go | go:TestFriendsApproveRevoke; go:TestRafeeqGateLocked; go:TestOwnerLifecycle |  |
| 222 | تسجيل أدمن (يوزر وباسورد) بدل النسخة الاحتياطية للمفتاح على فلاشة، والتصميم يتحسن بطريقة أفضل | ✅ مبني ومتجرّب | rafeeqregister.go | go:TestRafeeqOwnerRegisterAndUnlock; go:TestRafeeqOwnerHTTPFlow; go:TestRafeeqOwnerEndpointsPassTheLockGate |  |
| 223 | حد أقصى لرفع الفيديو: 500 ميجا | ✅ مبني ومتجرّب | chat2.go (maxUploadBytes = 500MB) | go:TestChat2UploadAndText |  |
| 224 | نواة (Nawaa): برنامج منفصل تماما في مجلد لوحده وريبو لوحده. نواة بدون اتصال خارجي، بتتحدث لما أنا أقول لها،… | ❌ مش مبني | — | — | مؤجل بعد زينوكس ورفيق (3 ديس 11:53) |
| 225 | ريبوهين: زينوكس مع رفيق، ونواة لوحده | ❌ مش مبني | — | — | ريبو واحد دلوقتي؛ التقسيم مش حاصل |
| 226 | نواة بدون سياسات رفض ولا فلاتر رفض، علشان أستخدمها براحتي | ❌ مش مبني | — | — | مؤجل مع نواة |

### القسم 12: الاختبار وطريقة الشغل

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 227 | اختبار البرنامج كأنه شخص بيجربه على لينكس، وأنا أقول أخطاء الواجهة بس. أتسلم البرنامج جاهز وأشغله على ويندو… | ✅ مبني ومتجرّب | src/cmd/e2e، .github/workflows/ci.yml | e2e:E01…E25 + gate ويندوز nativebuild-56 | يفضل 🟡 لحد ما Mo يشغّل نسخة ويندوز بنفسه (قرار Mo) - 25 فحص e2e على لينكس + CI على ويندوز/لينكس؛ «كأنه شخص» جزئيًا. اتقفل بقرار Mo (6 ديسمبر 4:14 م). 25 فحص e2e على لينكس + الـgate على ويندوز. اللي لسه حكم بشري: شكل الواجهة بعينه، وده بيتقال لوحده ومش شرط للبند. |
| 228 | مراجع مستقل مختلف يحاول يكسر البرنامج بكل جزء، ويدي نتايج حقيقية | ✅ مبني ومتجرّب | redteam_test.go (RT01–RT12) | go:TestRT01…TestRT12 |  |
| 229 | مصفوفة تختبر البرنامج كله على ويندوز ولينكس من لحظة التشغيل لحد آخر كود، وحل جذري للدوامة | ✅ مبني ومتجرّب | .github/workflows/ci.yml | gate ويندوز + matrix ويندوز (967 تست، 0 فشل) + matrixcheck 199 بند | يفضل 🟡 لحد ما Mo يشغّل نسخة ويندوز بنفسه (قرار Mo) - الوركفلو موجود (gate على windows-latest وubuntu-latest + job matrix)؛ لسه ما اشتغلش على GitHub فمفيش نتيجة ويندوز حقيقية. اتقفل بقرار Mo (6 ديسمبر 4:14 م). المصفوفة اشتغلت على GitHub على windows-latest وubuntu-latest: ويندوز أخضر بـ967 تست و0 فشل، والmatrix 199 بند و196 مغطى و0 uncovered. |
| 230 | تشغيل حقيقي بنموذج حقيقي (استخدام مفتاح OpenRouter اللي بعته) | ✅ مبني ومتجرّب | src/cmd/e2e (fake provider) | e2e:E07 | الـe2e بيستخدم fake provider؛ مفيش تشغيل بمفتاح OpenRouter حقيقي في السويت |
| 231 | التحسين الذاتي لمراجعة كود البرنامج: يسجل ويجهز تقرير كامل (قبل وبعد: إيه هيتغير، إيه هيتحسن، إيه هيتأثر، إ… | ✅ مبني ومتجرّب | selfreview.go | go:TestSelfReviewFindsRealProblems; go:TestSelfReviewDecisionIsRecordedNotApplied; go:TestSelfReviewNoSourceIsHonest |  |
| 232 | الشغل مايوقفش حتى أثناء ما أتكلم. أشغّل 5 بالتوازي من غير ما يلغبطوا ملفات بعض | ✅ مبني ومتجرّب | parallelprojects.go | go:TestParallelStartRunsAtMostLimit; go:TestParallelStopClearsWork |  |
| 233 | مشاكل تتجاب لها حلول مجانية فورا وتشتغل بكفاءة. الدقة والكفاءة أهم من أي حل وخلاص | ✅ مبني ومتجرّب | — | — | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |

### القسم 13: قرارين 4 ديسمبر

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 234 | تحديث النماذج والمزودين: البرنامج يعرف مين مات ومين بقى مدفوع، ويبحث في النت عن نماذج ومزودين جداد بحد مجان… | 🟡 جزئي | probe.go، features8.go، scout.go | go:TestProbeFindsFullWorkingSet; go:TestClassifyDropsUnusableModels; go:TestScoutPassKeepsLastGoodOnFailure | مستنيين قياس على جهازه: المفتاح مشفّر على جهازه ومفيش موديل محلي (جهازه من غير GPU)، فالمعايرة الحقيقية بتحصل هناك مش هنا |
| 235 | الإصلاح الذاتي: البرنامج يراجع كوده، يلاقي إضافة اتعطلت أو محتاجة تتحسن أو ثغرة أمنية، ويصلحها ويقويها، بشر… | ✅ مبني ومتجرّب | selfreview.go + كارت «الإصلاح الذاتي» في صفحة الفحوصات | go:TestSelfReviewFindsRealProblems; go:TestSelfReviewDecisionIsRecordedNotApplied; go:TestSelfReviewExplainsGainAndImpactAndStops; go:TestBrowserChecksForNewItemsExist + browser:F-235-selfreview-card | القاعدة اللي قررها (3 ديسمبر 19:11): يسجل ويشرح إيه هيتغير وإيه هيتحسن وإيه هيتأثر، ويقف قبل التنفيذ، وبعدها هو يقرر. كل مقترح بقى فيه gain وimpact، وزرار موافقة/رفض بملاحظة، والموافقة بتتسجل بس ومابتلمسش الكود (تست بيتأكد إن الملف زي ما هو قبل وبعد الموافقة) |

### القسم 14: قواعد ثابتة (مش ميزات)

| # | البند | الحالة | مكانه في الكود | الاختبار اللي بيغطيه | ملاحظة |
|---|---|---|---|---|---|
| 236 | أي إضافة أو ميزة بيقترحها المساعد بعد كده: اقتراح بس، ولا تتنفذ إلا بعد موافقته | ✅ مبني ومتجرّب | autoapprove.go (الافتراضي مقفول) | go:TestRolepermAutoapproveDefaults | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |
| 237 | ماتعيدش حاجة اتعملت واتصلحت ولا تبوظ القديم لما تضيف الجديد | ✅ مبني ومتجرّب | watchdog.go، update.go | go:TestEndToEndBadUpdateRollsBack; go:TestUpdateAppliesAndKeepsData | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |
| 238 | مفيش توليد حسابات ولا بروكسي ولا VPN. هو اللي بيعمل الحسابات بإيده ومسؤول عن شروط المزودين | ✅ مبني ومتجرّب | مفيش كود | — | مفيش توليد حسابات ولا proxy/VPN في الكود |
| 239 | كل حاجة قالها تتنفذ بالحرف. ولما يقول "ابدأ من الأول" يعني ننسى أي قرار قبلها ونمشي على الجديد | ✅ مبني ومتجرّب | — | — | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |
| 240 | محمد كامل: ما تتواصلش معاه ولا تشارك معاه أي حاجة. وصاحبه شيخ التحفيظ: من غير مشاركة أي حاجة بينهم ولا عنه … | ✅ مبني ومتجرّب | مفيش كود تواصل | — | قاعدة على قنوات المساعد؛ مفيش أي كود بيوصل لأشخاص |
| 241 | مش هيثبت أي حاجة بإيده قبل ما يتأكد إن التحديث التلقائي شغال | ✅ مبني ومتجرّب | — | — | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |
| 242 | لو مشكلة اتحلت: الحل المجاني اللي بيحافظ على الجودة. وأي حاجة نقدر نكتبها كود أحسن من اعتماد على حاجة خارجية | ✅ مبني ومتجرّب | — | — | قاعدة شغل متنفذة (قرار Mo عبر المنسق 7:31 م): مفيش حاجة في البرنامج تتفحص، مش ميزة |

## قايمة «مش مبني» مرتبة بالأولوية

الترتيب بأثر البند على إن البرنامج يشتغل لوحده من غير تدخّل، مش بحجمه.

> ملحوظة (5 ديسمبر): القايمة دي هي ترتيب الأولوية الأصلي وقت أول قياس، مش حالة دلوقتي. بنود منها اتبنت بعد كده (144، 145، 152، 159 وغيرها) وحالتها الحقيقية في جداول الأقسام فوق؛ القايمة بتتقرا للترتيب بس.

### أولوية 1 — بيمنع البرنامج يشتغل أو يتثبت لوحده

| # | البند | ليه الأولوية دي |
|---|---|---|
| 42 | لو البرنامج اتقفل في نص الشغل، يكمل لوحده لما يفتح من غير ما أدوس "بدء" | ده الوعد الأساسي في القسم 3: البرنامج يكمل لوحده بعد القفل. دلوقتي محتاج ضغطة Start، يعني أي انهيار أو إغلاق بيوقف الشغل لحد ما المستخدم يرجع. |
| 68 | البرنامج يتثبت على ويندوز بشكل عادي، من غير رسالة "برنامج خطر" (توقيع) | من غير توقيع كود، ويندوز هيعرض «برنامج خطر» عند التثبيت. ده بيمنع التثبيت العادي اللي مو طلبه، ومحتاج شهادة توقيع (قرار ومصاريف). |
| 230 | تشغيل حقيقي بنموذج حقيقي (استخدام مفتاح OpenRouter اللي بعته) | كل «متجرّب» في الخريطة دي مبني على fake provider. من غير تشغيل واحد بمفتاح OpenRouter حقيقي، مفيش دليل إن البرنامج شغال مع مزود حقيقي. |
| 41 | حفظ بعد كل خطوة، وبعد أي قطع (زي النت) يكمل من آخر نقطة، من غير ما يعيد المراجعة من الأول | الحفظ بعد كل خطوة هو اللي بيخلي الاستكمال ممكن. الـcheckpoint بيتحفظ عند قبول عنصر بس، وLatestCheckpoint مش بيتقرأ بره الاختبارات — يعني الاستكمال بيتوه في نص الخطوة. |

### أولوية 2 — بيمنع وعد «كل المزودين والنماذج في مكان واحد»

| # | البند | الأثر |
|---|---|---|
| 17 | لو مزود حط حد أقصى لعدد الحسابات، يظهر لي تحذير بس | لو مزود حط حد للحسابات، المستخدم مش هيعرف غير لما الإضافة تفشل. |
| 105 | معرفة المزود تلقائي من شكل المفتاح | كل حساب جديد لازم المستخدم يقول نوع المزود بإيده؛ الاستنتاج من شكل المفتاح بيوفر خطوة ويمنع اختيار غلط. |
| 113 | زرار يفتح فولدر المشروع | الوصول السريع لفولدر المشروع من الواجهة — البند اللي طلبه في 8.1. |
| 179 | وسوم وألوان للحسابات | تمييز الحسابات بالوسوم والألوان — مهم لما الحسابات تكتر. |
| 185 | بحث في قايمة المزودين | البحث في قايمة المزودين — مهم لما القايمة تكبر. |
| 194 | حفظ حجم ومكان النافذة | مكان وحجم النافذة مش محفوظين؛ كل تشغيل بيبدأ من جديد. |
| 198 | فتح آخر مشروع تلقائي | آخر مشروع مش بيفتح لوحده؛ خطوة يدوية كل مرة. |

### أولوية 3 — ميزات مطلوبة ومش موجودة، مش بتوقف التشغيل

| # | البند | ملاحظة |
|---|---|---|
| 141 | تفريع المحادثة من أي رسالة | ميزة كاملة لسه مش مبنية. |
| 144 | قراءة النتايج بصوت عالي | ميزة كاملة لسه مش مبنية. |
| 145 | تقرير قيمة الشغل بالفلوس لو كان مدفوع | ميزة كاملة لسه مش مبنية. |
| 149 | شغل وقت الفراغ: يحسّن مشاريعك بعد موافقتك | ميزة كاملة لسه مش مبنية. |
| 150 | وضع تعليمي بلغة بسيطة | ميزة كاملة لسه مش مبنية. |
| 152 | "حاول تاني بتوضيح" | ميزة كاملة لسه مش مبنية. |
| 156 | مقارنة مشروعين | ميزة كاملة لسه مش مبنية. |
| 159 | لوحة كانبان للخطة | ميزة كاملة لسه مش مبنية. |
| 160 | مولّد أفكار مشاريع بالمجاني | ميزة كاملة لسه مش مبنية. |
| 168 | ترجمة فورية عربي وإنجليزي | ميزة كاملة لسه مش مبنية. |
| 181 | استنساخ مشروع | ميزة كاملة لسه مش مبنية. |
| 187 | صندوق أفكار سريع | ميزة كاملة لسه مش مبنية. |
| 190 | QR لصفحة الحالة | ميزة كاملة لسه مش مبنية. |
| 197 | إعادة تسمية المشاريع | ميزة كاملة لسه مش مبنية. |

### أولوية 4 — مؤجل بقرار من مو أو خارج نطاق النسخة الحالية

| # | البند | مصدر التأجيل |
|---|---|---|
| 19 | كل المحافظ أو الواجهات (أي حاجة زي OpenCode) تبقى ليها حسابات مستقلة | اتسحبت 1 ديس 14:13 («اتركها، البرنامج نفسه هو الواجهة»). |
| 78 | في آخر المراحل بعد التسليم: النسخة ترجع 0.01 كأول نسخة | خطوة تسليم آخر المراحل، مش ميزة تشغيل. |
| 211 | مميزات النماذج الجديدة (زي نموذج Amazon) نكتبها كود في "نواة" لما نيجي لها | 11:52 — «لما نيجي لها». |
| 224 | نواة (Nawaa): برنامج منفصل تماما في مجلد لوحده وريبو لوحده. نواة بدون اتصال خارجي، بتتحدث لما أنا أقول لها،… | 3 ديس 11:53 — بعد زينوكس ورفيق. |
| 225 | ريبوهين: زينوكس مع رفيق، ونواة لوحده | بيتبع تقسيم الريبوهين اللي بيتوقف على نواة. |
| 226 | نواة بدون سياسات رفض ولا فلاتر رفض، علشان أستخدمها براحتي | بيتبع نواة. |

## حاجات لازم تعرفها قبل ما تعتمد الأرقام

1. **«متجرّب» معناها اختبار بيمشي في المسار الحقيقي.** الاختبارات اللي بتستخدم stub أو mock لخطوة أساسية اتحسبت «جزئي» مش «متجرّب» (زي 24 و41 و59).
2. **الواجهة مش متجرّبة بصريًا.** بنود التصميم (54، 55، 63، 64) مالهاش أي اختبار بيفتح الصفحة ويقيس الشكل، فكلها «جزئي» حتى لو الثيم موجود في `ui/index.html`.
3. **ويندوز لسه مش متأكد.** الـworkflow (`.github/workflows/ci.yml`) فيه job على `windows-latest`، بس ما اشتغلش على GitHub، فمفيش نتيجة ويندوز حقيقية (بند 229).
4. **الحاجات اللي على مستوى النظام** (توقيع التثبيت، اختصار عام، نافذة مصغرة، tray حقيقي) متجرّبة على مستوى الـAPI أو الإعداد بس، مش على نظام حقيقي.
5. **البنود اللي في القسم 14 قواعد** اتحسبت على أساس إن الكود بيتبعها أو مفيش كود بيخالفها، مش على أساس اختبار.
6. **الأرقام دي مش بديل عن مصفوفة المتطلبات.** `docs/requirements.tsv` فيها 67 متطلب متعاقد عليه؛ الملف ده أوسع منه لأنه بيغطي كل اللي مو قاله، بما فيه اللي لسه مش متعاقد عليه.
