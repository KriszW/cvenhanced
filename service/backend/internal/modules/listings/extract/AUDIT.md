# Extraction accuracy audit

A measurement of how right the extracted metadata is on real listings, the rule fixes it led to,
and the same sample measured again.

## The sample

- **Date:** 2026-11-28.
- **Data:** local development stack, read only through `GET /api/v1/listings` and
  `GET /api/v1/listings/{id}`: 1,308 listings posted within 30 days. Nothing was written.
- **Comparison:** stored values before the rule updates vs. the updated extraction rules.
- **Draw:** 50 listings, stratified by source and work mode with a fixed random seed: Arbeitnow 16
  (4 each of hybrid, onsite, remote, unknown), devjobs.at 5, profession.hu 6, No Fluff Jobs 5,
  Himalayas 4, Jobicy 4, Remote OK 4, We Work Remotely 4, Working Nomads 2 (all it had). LinkedIn
  and Remotive had no listings. 20 remote, 10 hybrid, 6 onsite, 14 unknown as extracted.
- **Judging:** from the listing's own title, description, location and salary texts only (no
  request to the job sites). A value the source states in its own fields wins (D-14), so it was
  judged like any other value.

Per field each listing is **right**, **wrong** (a value that is not true; for tech, any
technology that is not the job's) or **missed** (unknown or empty where the listing says it;
for tech, a technology the job asks for that is absent). Tech counts the job's technologies:
one named only as context (the company's history, a list of other open roles) is wrong.

## Results

| Field | Before: right / wrong / missed | After re-extraction (stored listings) | After, new intake |
|---|---|---|---|
| Tech stack | 38 / 5 / 7 | 47 / 3 / 0 | 47 / 3 / 0 |
| Work mode | 47 / 2 / 1 | 47 / 2 / 1 | 48 / 1 / 1 |
| Location (cities, countries) | 46 / 1 / 3 | 47 / 0 / 3 | 47 / 0 / 3 |
| Remote restriction | 45 / 2 / 3 | 45 / 2 / 3 | 45 / 2 / 3 |
| Seniority | 45 / 4 / 1 | 46 / 4 / 0 | 46 / 4 / 0 |
| Employment type | 47 / 2 / 1 | 47 / 2 / 1 | 48 / 1 / 1 |
| Salary | 41 / 0 / 9 | 50 / 0 / 0 | 50 / 0 / 0 |
| **All fields (350)** | **309 (88.3 %)** | **329 (94.0 %)** | **331 (94.6 %)** |

"After re-extraction" is what `server reextract` makes of the stored listings: it keeps every
known work mode, seniority and employment type (the source may have stated it, and that is not
stored apart, see the listings README), so two fixes reach only new listings: the last column
applies the new rules where the source stated nothing.

## What was wrong, with examples

**Tech stack** (12 listings).
- Words that are not the technology: "Unity Catalog" read as the Unity engine (BKK Zrt., Data
  Platform Engineer); "CSS" from a class name in HTML the source had escaped twice, so the stored
  description still held `<p class="css-…">` (SumUp, Senior Software Engineer – Observability).
- Missed: "(Go preferred)" (SumUp); technologies not in the dictionary: Microsoft Dynamics 365
  (HSO), Yocto (rk-management), Delphi, Pascal and GitLab (SMC Austria), htmx, Alpine.js and
  LangChain (hurra.com), Maven, Gradle and SOAP (Euvic), IBM MQ and SOAP (KELER), OpenStack
  (Deutsche Telekom IT Solutions).
- Left (not rule-fixable without a model): technologies named only as context: Kafka in
  "co-creator of Apache Kafka" (Oscilar), SAP for a recruiter at an SAP consultancy (cbs), and 26
  technologies from a "Not your tech stack?" list of other roles (Lemon.io).
- Beyond the sample, the 279 stored listings that carry one of 33 technologies with ambiguous
  names were checked: **Chef** was wrong 9 times of 10 ("Chef de projet", "Chef de chantier",
  "our in-house chef", German "Chef" = boss), **Vault** 4 of 6 ("Key Vault", "a vault of data"),
  **Unity** 13 of 21 (Databricks' "Unity Catalog" in a boilerplate paragraph), **Vue.js** 7 of 17
  (French "point de vue", "en vue de"), **Flink** 2 of 6 (the grocery company in customer lists),
  **Tableau** 1 of 16 ("tableau de suivi"), **Scala** 1 of 10 (Dutch "een breed scala aan").

**Work mode** (3). Onsite read from "In-office culture" in a posting with three anchor days a week
(Sonar: hybrid); Arbeitnow's remote flag on a Dutch posting that says "Hybride werken" (HSO);
"Remote working possibility" not read because profession.hu's text runs list items together
("…trusting mannerRemote working possibility…", Deutsche Telekom IT Solutions). Latent errors the
text rules make on sources without a work mode field: "hybrid cloud", "hybrid connectivity",
"hybrid products" read as hybrid (NIX, Cribl, MetaMask), "remote monitoring product" as remote
(Outsight), "the option to work from home" as remote (REWE, devjobs.at).

**Location** (4). "Österreich" stored as a city next to Vienna (REWE, devjobs.at); Orly and
Veenendaal not in the gazetteer; a field-sales job whose places are only in the description.

**Remote restriction** (5). We Work Remotely's "Anywhere in the World" on jobs whose text says
US federal East Coast (Ping Identity) or US, EMEA, LATAM and Canada except France, Italy and
Germany (MetaMask); restrictions stated only in the description ("Strefa czasowa: Polska", "choose
where you live").

**Seniority** (5). The source's level over the title: Arbeitnow "Entry" on a Werkstudent posting,
devjobs.at "Junior" on an internship, Jobicy "Senior" on a Principal Engineer; "Market Lead DACH /
Senior Account Executive" read as lead (the text: a senior individual contributor); "Associate
Software Engineer" not read (SEON).

**Employment type** (3). Contract read from "vendor/contractor relationships" (Warner Music
Group); devjobs.at's full-time on an internship; part-time Werkstudent (20 hours a week) missed.

**Salary** (9 missed, none wrong). Every miss was a salary stated in the description, which the
rules did not read: "Base salary: $110k–$130k USD" (Constructor), "Gehalt: 1.500 Euro pro Monat
(brutto)" (Immo-Marketer), "HUF 15.5M – HUF 21M compensation range" (SEON), a line holding only
"$110,000-$135,000" (Vultr), "Base Salary Range / $265,000—$320,000 USD" (Cribl), and four more.

## The fixes

Each comes with regression tests built from the audited text (`extract_test.go`,
`location_test.go`, `reextract/`).

| Fix | Where |
|---|---|
| Chef, Vault, Flink need technical context (`~`); Vue, Scala, Tableau are case-sensitive (`=`); "Unity Catalog" is not Unity | `tech.txt`, `tech.go` (`notBefore`) |
| New technologies: Delphi, Pascal, SOAP, IBM MQ, Maven, Gradle, GitLab, htmx, Alpine.js, LangChain, OpenStack, Yocto, Dynamics 365 | `tech.txt` |
| "Go preferred" is Go | `tech.go` (`roleWords`) |
| HTML escaped twice is decoded twice | `text.go` |
| Work mode: hybrid for "anchor days", "the option to work from home", "remote working possibility", Dutch "hybride"; in descriptions "hybrid cloud" and the like and "remote monitoring" and the like say nothing; several LinkedIn tags (`#LI-Remote #LI-Hybrid`) cancel out | `rules.go` |
| "contractor" alone is not a contract ("as a contractor" is) | `rules.go` |
| "Associate" is junior when the title names no other level | `rules.go` |
| A country given as a city becomes the country | `location.go` |
| A salary stated in the description: an amount or range with a currency near a pay word (salary, compensation, Gehalt, fizetés, stawka, OTE…) or alone on its line, never near a perk or company figure (budget, stipend, cafeteria, valuation…) | `salarytext.go`, used by `intake.Prepare` when the source gives none |

Not fixed here, as follow-ups: profession.hu's description text loses the separators between list
items (an adapter matter); the gazetteer misses some towns (Orly, Veenendaal); remote
restrictions stated only in descriptions; a source's level against an explicit title word
(D-14 lets the source win); technologies named only as context.
