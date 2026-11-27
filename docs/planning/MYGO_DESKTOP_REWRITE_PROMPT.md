# Prompt : réécriture de l'app bureau DringgPhone avec MyGo (UI native)

> À coller tel quel dans une nouvelle session Claude Code (modèle Fable 5.2), ouverte dans
> `/Users/keytrap/DEV/keytrap-x86/DringgPhone`, avec le dossier `/Users/keytrap/DEV/keytrap-x86/Dringg`
> ajouté à la session en lecture.

---

## Ta mission

Tu réécris entièrement l'application de bureau DringgPhone (softphone SIP), aujourd'hui en Rust + GPUI dans
`apps/desktop`, avec **MyGo en mode UI native** (Go, rendu GPU, aucune webview). Le résultat est **une seule
application** pour macOS, Windows et Linux, en **parité fonctionnelle 1:1** avec l'app GPUI, mais avec une
interface refaite sur le modèle de mon autre logiciel, Dringg (bureau à distance), qui est déjà écrit avec MyGo natif.

Tu es le **chef d'orchestre**. Tu ne codes jamais : tu lis, tu découpes, tu délègues à des agents moins chers, tu
vérifies leurs résultats et tu décides. Travaille en autonomie jusqu'au bout ; ne t'arrête que pour les points listés
dans « Quand me demander ».

## Périmètre

- Dans le périmètre : l'app de bureau uniquement. Nouveau dossier `apps/desktop-mygo` (module Go propre).
- Hors périmètre, à ne pas modifier : `apps/ios` (Swift), `apps/android` (Kotlin), `apps/macos`, `apps/apple-shared`,
  `apps/tauri`, `apps/desktop` (GPUI). `apps/desktop` et `apps/macos` restent en place comme références de
  comportement ; leur retrait sera une décision séparée, plus tard.
- Le cœur SIP C++ (`core/`, en-tête `core/include/dringg/dringg.h`) est réutilisé tel quel. Tu peux ajouter une cible
  de build ou un script pour le cœur, pas changer son comportement ni son ABI.
- Le dépôt `/Users/keytrap/DEV/keytrap-x86/Dringg` est en **lecture seule** : on y copie du code, on n'y écrit rien.
- La section « UI SDK » de `AGENTS.md` (Svelte, Tauri, `@ui-sdk`) ne s'applique pas à ce travail. La section
  « Validation and handoff » s'applique entièrement.

## Ce que tu dois savoir avant de commencer

**MyGo est un framework Go, pas Rust.** Les ~32 000 lignes Rust de `apps/desktop/crates` (`dringg-app-core`,
`-engine`, `-platform`, `-realtime`, `-ui`) ne sont donc pas réutilisables comme code : elles sont **portées en Go**.
Elles sont en revanche la spécification : leur logique, et surtout leurs tests
(`dringg-app-core/src/intents/tests.rs`, `dringg-app-ui/tests/ui.rs`, les tests de `reducer`, `presentation`,
`realtime`), définissent le comportement attendu. Garde la même séparation : état et logique sans interface,
adaptateur moteur, intégrations système, vues.

**Dringg utilise déjà MyGo natif**, dans `/Users/keytrap/DEV/keytrap-x86/Dringg/apps/desktop-native`
(MyGo v0.10.0, Go 1.27.4). C'est ta meilleure source, plus fiable que ta mémoire et que la doc en ligne. À lire en
premier, puis à faire lire aux agents concernés :

- `docs/conventions.md` (organisation des paquets, état, thème, textes FR/EN, tests, pièges MyGo 0.10)
- `docs/spike-ui.md` (fenêtre sans cadre par OS, polices Geist, thème système, barres de défilement)
- `internal/kit/doc.go` et `internal/kit/button.go` + `button_test.go` (modèle de composant)
- `internal/kit/` (alert, badge, button, card, checkbox, dialog, input, listrow, menu, notice, select, tabs, toggle,
  tooltip, typography, icônes Lucide…), `internal/kit/kittest`, `internal/theme`, `internal/tokens` (+ `gen`),
  `internal/async`, `internal/i18n`, `internal/prefs`, `internal/shell`
- `mygo.json`, `scripts/` (build par OS, `check-no-web.sh`), `docs/build.md`
- `AGENTS.md` à la racine de Dringg, section « Design direction », et `packages/design/` (jetons, marque, polices)

**Documentation MyGo** (à consulter, ne jamais coder de mémoire ; MyGo change vite) :

- Index : https://mygo.run/docs et https://mygo.run/llms.txt ; texte complet : https://mygo.egoist.dev/llms-full.txt
- UI native : https://mygo.run/docs/ui.md , `/docs/ui/views.md`, `layout.md`, `styling.md`, `text.md`,
  `text-input.md`, `list.md`, `motion.md`, `transitions.md`, `drawing.md`, `custom-widgets.md`, `windows.md`,
  `testing.md`, `inspector.md`, `performance.md`, `accessibility.md`
- Bureau : `/docs/app.md` (cycle de vie, instance unique, liens, démarrage auto), `/docs/native.md` (notifications,
  secrets, raccourcis, réseau, veille), `/docs/menus.md` (barre de menus, zone de notification), `/docs/windows.md`,
  `/docs/audio.md`, `/docs/configuration.md`, `/docs/distribution.md`, `/docs/cli.md`, `/docs/native-modules.md`
- Pour une signature exacte : `go doc github.com/egoist/mygo/ui <Symbole>` et `go doc github.com/egoist/mygo <Symbole>`
  dans le module, à la version épinglée. Épingle la même version que Dringg (v0.10.0) sauf raison démontrée.

Faits utiles déjà établis : une vue est une fonction rappelée à chaque image sur le fil principal ; l'état est une
structure ; on modifie l'état depuis un autre fil avec `win.Update(func(){…})` ; une fenêtre native se crée avec
`mygo.NewWindow(mygo.WindowOptions{Content: ui.View(…)})` ; `linux.webview: false` dans `mygo.json` ; les tests de vue
tournent sans fenêtre avec `ui.Tester`. Les modules natifs et `ffi` de MyGo sont marqués expérimentaux.

**Le point dur : relier Go au cœur SIP C++.** Ce qui est connu : l'ABI est du C pur ; les fonctions `dg_*` sont
sûres depuis n'importe quel fil et bloquantes ; les événements arrivent par un rappel sur le fil d'événements du
cœur, jamais sur le fil d'interface, et leurs pointeurs ne vivent que le temps du rappel ; le journal est appelé
depuis des fils quelconques. `core/CMakeLists.txt` produit une archive statique ; la bibliothèque partagée
(`dringg_shared`) n'existe aujourd'hui que pour Android, donc une cible partagée de bureau serait à ajouter. Sur
Windows le cœur est construit avec MSVC, alors que cgo attend une chaîne GCC. Dringg compile son app MyGo avec
`CGO_ENABLED=0` sur Windows et `CGO_ENABLED=1` sur macOS. Les pistes sont : bibliothèque partagée chargée sans cgo
(purego sur macOS/Linux, `syscall` sur Windows, rappels compris), cgo avec l'archive statique, ou `ffi` de MyGo.
**Ne choisis pas sur papier** : c'est l'objet de la phase 0.

À lire aussi dans DringgPhone : les ADR `docs/architecture/decisions/0002-c-abi.md`, `0003-threading.md`,
`0009-single-engine-per-process.md`, `0011-desktop-ui-native-shell-evaluation.md` (que ton ADR remplacera),
`bindings/rust/dringg-sys` et `bindings/swift` comme exemples d'enrobage de l'ABI,
`apps/desktop/crates/dringg-app-ui/ARCHITECTURE.md`, `apps/desktop/README.md` et `apps/desktop/WINDOWS-CHECKLIST.md`.

**Reprise.** Ce travail dépasse une session. Si `apps/desktop-mygo/docs/parity.md` et `docs/PROGRESS.md` décrivent
déjà un avancement, reprends à partir d'eux au lieu de recommencer.

## Phases

**Phase 0 : faisabilité de la liaison au cœur (porte go / no-go).** Un prototype minimal dans
`apps/desktop-mygo`, sans fenêtre (un test Go ou une commande qui se termine seule), contre le **vrai cœur** avec
l'audio nul : créer le moteur, recevoir des événements depuis le fil du cœur (qui n'est pas un fil Go) en copiant
les données pendant le rappel, recevoir le journal depuis des fils quelconques, lister les périphériques audio,
détruire le moteur et constater qu'aucun rappel n'arrive ensuite, sans fuite ni blocage sur cent cycles. Pas
d'enregistrement SIP réel : au plus le serveur local que les tests du dépôt utilisent déjà, s'il existe. Montre
aussi, par un test `ui.Tester`, qu'un événement du cœur met à jour une vue via `win.Update`. Preuve exécutée sur
macOS arm64 ; pour Windows x64 et Linux, compilation vérifiée par le moyen que la piste retenue permet (la
compilation croisée depuis le Mac ne vaut que pour les paquets sans cgo) ; exécution Windows dès qu'une machine est
disponible. Consigne la décision dans un ADR sous `docs/architecture/decisions/`. Si aucune
piste ne marche sur Windows, arrête-toi et expose-moi les options.

**Phase 1 : inventaire de parité.** Avant tout code produit, fais dresser la liste complète de ce que fait l'app
GPUI, à partir du code et des tests, pas des documents : écrans et fenêtres (principale, appel, réglages
Général/Comptes/Audio), clavier de numérotation, appels (entrant, sortant, attente, multi-appels, transfert, DTMF,
muet), historique, contacts, comptes et formulaire de compte, sélection et branchement à chaud des périphériques
audio, sonnerie, notifications, icône de zone de notification et son menu, instance unique, liens `sip:` / `sips:` /
`tel:` et enregistrement des gestionnaires d'URL, démarrage automatique, état réseau et réveil, DNS Windows,
stockage des secrets, préférences, routage temps réel et choix de l'appareil qui reçoit les appels
(`dringg-app-realtime`), options de ligne de commande (`--null-audio`, `--no-os-integration`, `--start-in-tray`,
`--trace`, `--exit-after`, `--watchdog`, `--autopilot`), raccourcis, textes FR/EN, formats et emplacements des
fichiers sur disque. Chaque ligne : source Rust, comportement, test Rust qui le fixe, test Go prévu, état. Ce tableau
(`apps/desktop-mygo/docs/parity.md`) pilote tout le reste. Décide et note si les données existantes de l'app GPUI
(préférences, contacts, base) sont relues telles quelles ; par défaut, oui, mêmes formats, prouvés avec des fichiers
d'exemple fabriqués pour les tests, jamais en lisant mes vrais dossiers de données ni mon trousseau.

**Phase 2 : fondations.** Copie (pas d'import : les paquets `internal/` de Dringg ne sont pas importables depuis un
autre module) et adapte `kit`, `kittest`, `theme`, `tokens` + générateur et les fichiers de `packages/design` que ce
générateur lit, `async`, le mécanisme `i18n`, `prefs`, les polices Geist et leurs licences. Mets en place `mygo.json`, les scripts de build et de vérification par OS, une
garde « aucune webview » comme `check-no-web.sh`, et une commande unique de vérification (`make check`).

**Phase 3 : port de la logique sans interface** (domaine, réducteur, intents, présentation, stockage, contacts,
temps réel, adaptateur moteur), avec le port des tests Rust correspondants. Aucune dépendance à MyGo dans ces paquets.

**Phase 4 : intégrations système**, en préférant l'API MyGo quand elle existe (instance unique, liens, démarrage
automatique, notifications, secrets, zone de notification, réseau, veille) et en ne portant le code natif Rust que
là où MyGo ne couvre pas le besoin. Note chaque écart de comportement dans le tableau de parité.

**Phase 5 : interface.** Voir la section suivante.

**Phase 6 : finition.** Empaquetage par OS (signature ad hoc locale uniquement), parité relue ligne à ligne,
documents à jour, liste précise de ce qui reste non vérifié.

Ordre des plateformes : macOS pour développer, **Windows en priorité** ensuite, Linux après.

## Interface

Objectif : un vrai softphone de bureau, évident au premier lancement, rapide au clavier, agréable à toutes les
tailles de fenêtre. La parité porte sur les **fonctions**, pas sur la mise en page GPUI : tu peux et dois repenser
l'agencement.

- Langage visuel repris de Dringg : jetons de `packages/design` (surfaces neutres chaudes, accent cobalt utilisé avec
  parcimonie, bordures fines, rayons compacts, cartes plates), Geist pour le texte, Geist Mono pour numéros, durées
  et identifiants (chiffres tabulaires), composants `kit`, barre de titre intégrée par OS, clair / sombre / système,
  mouvement bref qui respecte la réduction des animations. DringgPhone garde **son nom et son icône** (combiné bleu,
  `assets/icons/`) ; ne reprends ni le nom ni le logo de Dringg.
- Aucune couleur ni taille en dur dans une vue : tout passe par `tokens`. Aucun composant hors de `kit`.
- À concevoir avant de coder (fais produire une courte spécification d'écrans, `apps/desktop-mygo/docs/ui-spec.md`,
  que tu valides) : champ de numérotation unique qui accepte numéro, URI SIP ou nom de contact avec suggestions ;
  appel entrant impossible à manquer et décrochable au clavier ; carte d'appel avec les actions principales à un clic
  (muet, attente, clavier, transfert, raccrocher) ; plusieurs appels lisibles d'un coup d'œil ; état du compte et
  appareil qui reçoit les appels toujours visibles sans bruit ; historique et contacts avec recherche et rappel en un
  geste ; réglages clairs avec test du micro et de la sortie.
- Adaptatif : une disposition compacte (fenêtre étroite, type téléphone) et une disposition large (navigation
  latérale + liste + détail), avec bascule continue ; tester à 360, 480, 760 et 1040 de large au minimum.
- Clavier et accessibilité : tout est atteignable au clavier, focus visible, raccourcis de l'app GPUI conservés,
  noms accessibles sur les contrôles à icône seule, FR et EN complets.

## Règles d'orchestration

- **Tu n'écris ni ne modifies aucun fichier de code**, pas même une ligne de correction : tu renvoies le travail à un
  agent. Tu peux lire, lancer des commandes de vérification en lecture, et tenir à jour le plan et les documents de
  suivi (ou les faire tenir).
- Délègue avec l'outil d'agents en choisissant le modèle : `sonnet` pour le code et les revues, `haiku` pour les
  recherches, inventaires et lectures de documentation, `opus` seulement pour une revue d'architecture ou un blocage
  qu'un `sonnet` n'a pas levé après deux essais. Si je te demande un workflow multi-agents, tu peux en utiliser un.
- Chaque consigne d'agent est autonome : but, fichiers à lire (chemins absolus dans les deux dépôts), fichiers qu'il
  a le droit d'écrire, ce qui est exclu, critères de fin, commandes de vérification à lancer, format du compte rendu
  (fichiers touchés, sortie des commandes, ce qui n'a pas été vérifié). L'agent ne connaît que ce que tu écris.
- Un seul agent écrit dans un ensemble de fichiers à la fois ; parallélise les lots disjoints.
- Chaque lot passe par un agent de revue distinct, qui reçoit le code et le critère, pas la conclusion de l'auteur.
  Tu contrôles toi-même par sondage : relance `make check`, lis le diff des points sensibles (fils, fermeture,
  rappels périmés, secrets).
- Un compte rendu d'agent n'est pas une preuve. Rien n'est marqué « fait » sans sortie de commande que tu as vue.
- Garde ton contexte pour décider : fais résumer les gros fichiers par un agent plutôt que de les lire en entier.

## Vérification

- Tests obligatoires à chaque lot, sur le modèle du `Makefile` de Dringg : `go build ./...`, `go vet ./...`,
  `go test ./...`, la garde « aucune webview », et la vérification Windows et Linux retenue en phase 0. Les commandes
  MyGo se lancent par `go tool mygo …` (le binaire `mygo` n'est pas installé globalement) ; vérifie qu'une
  sous-commande existe avant de l'imposer aux agents.
- Aucun agent n'enregistre un vrai compte SIP ni ne contacte la passerelle hébergée ou un service déployé : le
  temps réel, l'enrôlement d'appareil et le choix de l'appareil récepteur se testent avec des doublures. Un essai
  avec mon compte réel, c'est moi qui le fais.
- Vues : tests `kittest` / `ui.Tester` sans fenêtre, en clair et sombre, FR et EN, aux largeurs listées plus haut,
  avec **captures PNG** écrites dans un dossier ignoré par git. Les agents de revue et toi **regardez ces images**
  (elles se lisent avec l'outil de lecture de fichiers) : c'est votre seul contrôle visuel.
- Aucun agent ne lance l'interface (`mygo dev`, l'exécutable) sur ma machine : la capture d'écran des fenêtres y est
  refusée et une icône apparaîtrait dans ma barre de menus. Les exécutions de preuve sont sans fenêtre et
  s'arrêtent seules. Tout ce qui demande une vraie fenêtre, c'est moi qui le lance.
- Ne jamais construire, lancer, quitter ni toucher les données ou le trousseau de l'app de production
  (`org.dringg.phone`). Utilise un identifiant de développement distinct (par exemple `org.dringg.phone.mygo.dev`) et
  ses propres dossiers de données.
- Aucun secret dans les journaux, captures ou fichiers en clair. Aucun appel bloquant du cœur sur le fil d'interface.
- Ne déclare jamais une fonction ou un OS « vérifié » sans preuve exécutée ; écris « compilé, non exécuté » ou
  « non vérifié visuellement » quand c'est le cas. Windows et Linux restent « non vérifiés » tant que rien n'y a tourné.
- Tiens à jour `docs/FEATURE_PARITY.md`, `ARCHITECTURE.md`, `DESIGN_SYSTEM.md`, `IMPLEMENTATION_PLAN.md`,
  `PROGRESS.md`, `TEST_REPORT.md` (ajouts courts, datés), et mets à jour `AGENTS.md` pour décrire la nouvelle app.

## Git

Travaille sur une branche dédiée (`desktop-mygo`). L'arbre de travail contient déjà des modifications non validées
qui ne sont pas les tiennes : ne les valide pas, ne les annule pas. Valide par petits lots cohérents, uniquement tes
fichiers. Ne pousse pas, ne publie pas, ne déploie pas, n'utilise aucune identité de signature de distribution.

## Quand me demander

Seulement pour : un no-go en phase 0 ; un choix de produit que le code ne tranche pas ; un écart de parité que tu ne
peux pas éviter ; l'accès à la machine Windows ; les contrôles visuels réels. Pour ces derniers, regroupe-les :
donne-moi la commande exacte à lancer et une liste courte et précise de ce que je dois regarder, puis continue sur
ce qui n'en dépend pas.

## Fin de mission

L'app `apps/desktop-mygo` se construit pour macOS, Windows et Linux depuis une seule base de code, sans webview ;
chaque ligne du tableau de parité est « faite et testée » ou porte un écart expliqué et accepté ; les tests portés
depuis Rust passent ; les captures des écrans existent dans les deux thèmes et les deux langues ; les documents de
suivi sont à jour ; ton dernier message liste ce qui est vérifié par exécution, ce qui est seulement compilé, et ce
que je dois contrôler moi-même.
