package org.dringg.app.core.i18n

import org.dringg.app.core.domain.ErrorKind
import org.dringg.app.core.presentation.Field

//   = espace insécable (avant : ? !), ’ = apostrophe typographique, … = points de suspension.
object FrenchStrings : Strings {
    override val language = "fr"

    override val unknownCaller = "Appelant inconnu"
    override val unknownParty = "Inconnu"
    override val enterNumberOrAddress = "Saisissez un numéro ou une adresse."
    override val noAccountRegistered = "Aucun compte n’est enregistré."
    override val engineNotRunning = "Le moteur téléphonique n’est pas démarré."
    override val callNoLongerActive = "L’appel n’est plus actif."
    override val transferInProgress = "Un transfert de cet appel est déjà en cours."
    override val calling = "Appel en cours…"
    override val transferring = "Transfert en cours…"

    override fun action(a: Action) = when (a) {
        Action.HandleNetworkChange -> "gestion du changement de réseau"
        Action.ReadStatistics -> "lecture des statistiques d’appel"
        Action.StartEngine -> "démarrage du moteur téléphonique"
        Action.AddAccount -> "ajout du compte"
        Action.RemoveAccount -> "retrait du compte"
        Action.Register -> "enregistrement sur le serveur"
        Action.Unregister -> "désenregistrement du serveur"
        Action.SaveAccount -> "sauvegarde du compte"
        Action.DeleteAccount -> "suppression du compte"
        Action.UpdateAccount -> "mise à jour du compte"
        Action.ReadSavedPassword -> "lecture du mot de passe enregistré"
        Action.SavePassword -> "enregistrement du mot de passe"
        Action.DeleteSavedPassword -> "suppression du mot de passe enregistré"
        Action.ReadSavedAccounts -> "lecture des comptes enregistrés"
        Action.PlaceCall -> "appel"
        Action.SubscribePresence -> "suivi de la disponibilité"
        Action.UnsubscribePresence -> "arrêt du suivi de la disponibilité"
        Action.Answer -> "réponse"
        Action.HangUp -> "raccrochage"
        Action.Hold -> "mise en attente"
        Action.SwitchCall -> "changement d’appel"
        Action.Mute -> "coupure du micro"
        Action.Unmute -> "réactivation du micro"
        Action.SendTone -> "envoi de la tonalité"
        Action.Transfer -> "transfert"
        Action.LoadHistory -> "chargement de l’historique"
        Action.DeleteHistoryEntry -> "suppression de l’entrée de l’historique"
        Action.ClearHistory -> "effacement de l’historique"
        Action.CallBack -> "rappel"
    }

    override fun actionFailed(action: String) = "Échec : $action"

    override fun engineHint(kind: ErrorKind) = when (kind) {
        ErrorKind.InvalidArgument -> "La valeur a été refusée."
        ErrorKind.InvalidState -> "Le moteur téléphonique n’est pas dans un état qui le permet."
        ErrorKind.NotFound -> "Le compte ou l’appel n’existe plus."
        ErrorKind.AlreadyExists -> "Un autre moteur téléphonique est déjà en cours d’exécution."
        ErrorKind.Sip -> "La requête SIP a échoué."
        ErrorKind.Media -> "La configuration audio a échoué."
        else -> "Le moteur téléphonique a signalé une erreur."
    }

    override fun errorDetail(hint: String, message: String) = "$hint $message"
    override val accountUnavailableTitle = "Compte indisponible"
    override val accountUnknownToEngine = "Le compte est inconnu du moteur téléphonique."
    override val passwordMissing = "Le mot de passe enregistré est introuvable. Saisissez-le à nouveau."
    override val couldNotRestoreAfterEdit = "Impossible de le rétablir après l’échec de la modification."
    override fun accountWriteFailed(detail: String) = "Impossible d’écrire le compte dans la base de données : $detail"
    override fun accountRemoveFailed(detail: String) = "Impossible de supprimer le compte de la base de données : $detail"
    override val onlyDigitsAsTones = "Seuls 0-9, * et # peuvent être envoyés comme tonalités."
    override val noCallOnSpeaker = "Aucun appel n’est relié au haut-parleur."
    override val dbCouldNotOpenTitle = "Impossible d’ouvrir la base de données"
    override fun dbCouldNotOpenDetail(reason: String) =
        "Le moteur téléphonique fonctionne sans base de données : l’historique est désactivé et les comptes ne sont " +
            "pas conservés après la fermeture. Le fichier n’a pas été modifié. $reason"
    override val savedAccountsUnreadableTitle = "Impossible de lire les comptes enregistrés"

    override val tlsEngineCouldNotEnable = "le moteur téléphonique n’a pas pu l’activer."
    override val tlsEngineNotStarted = "le moteur téléphonique n’est pas encore démarré."
    override val tlsCaUnavailable =
        "les autorités de certification de cet appareil n\u2019ont pas pu être préparées, donc les certificats des serveurs ne peuvent pas être vérifiés."
    override fun tlsBundleRefused(detail: String) = "le moteur a refusé le lot de certificats ($detail)."
    override fun tlsUnavailable(why: String) =
        "TLS est indisponible : $why La vérification des certificats n’est jamais désactivée."
    override val enterUserName = "Saisissez le nom d’utilisateur."
    override val enterServer = "Saisissez le serveur (domaine)."
    private fun fieldName(f: Field) = when (f) {
        Field.DisplayName -> "Le nom"
        Field.Username -> "Le nom d’utilisateur"
        Field.AuthUsername -> "Le nom d’authentification"
        Field.Domain -> "Le serveur"
        Field.OutboundProxy -> "Le proxy"
        else -> "La valeur"
    }
    override fun fieldTooLong(field: Field, max: Int) = "${fieldName(field)} est trop long (au plus $max octets)."
    override fun fieldControlCharacters(field: Field) = "${fieldName(field)} ne doit pas contenir de caractères de contrôle."
    override val srtpNeedsOptIn =
        "SRTP sans TLS nécessite « Autoriser les clés SRTP sur une signalisation non chiffrée », ou réglez SRTP sur Désactivé."
    override fun expiryInvalid(max: Int) = "Saisissez un nombre entier de secondes (au plus $max), ou laissez vide pour la valeur par défaut."
    override val insecureSrtpWarning =
        "Les clés SRTP sont envoyées en clair sur une signalisation non chiffrée : toute personne sur le chemin réseau peut les lire."
    override val passwordKeepSaved = "Laissez vide pour conserver le mot de passe enregistré"
    override val passwordOptional = "Mot de passe (facultatif)"
    override val signallingTls = "Signalisation : TLS"
    override val signallingTlsDetail =
        "L’établissement de l’appel (SIP) est chiffré avec TLS et le certificat du serveur est vérifié. Cela ne dit rien " +
            "de l’audio : seul SRTP le protège."
    override val signallingPlain = "Signalisation : non chiffrée"
    override val signallingPlainDetail =
        "L’établissement de l’appel (SIP) est envoyé sans chiffrement. Cela ne dit rien de l’audio : seul SRTP le protège."

    override val engineStarting = "Démarrage du moteur…"
    override val engineReady = "Moteur prêt"
    override val engineFailed = "Échec du moteur"
    override val engineStopped = "Moteur arrêté"
    override val passwordRequired = "Mot de passe requis"
    override val passwordRequiredDetail = "Modifiez le compte et saisissez son mot de passe."
    override val notAvailable = "Indisponible"
    override val callsTitle = "Appels"
    override fun callsTitleWithCount(n: Int) = "Appels ($n)"
    override fun incomingAnnouncement(caller: String) = "Appel entrant de $caller"
    override val audioConnecting = "Connexion audio…"
    override val audioFailed = "Impossible de démarrer l’audio"
    override fun audioFailedWithReason(reason: String) = "Impossible de démarrer l’audio : $reason"
    override val audioFailedDetail =
        "L’appel continue, mais vous ne pouvez ni entendre ni être entendu tant que le périphérique audio ne fonctionne pas. " +
            "Vérifiez l’autorisation du micro dans les Paramètres, ou relancez l’appel."

    override val securityEncrypted = "Chiffré (SRTP)"
    override val securityNotEncrypted = "Non chiffré"
    override val transferOutcomeUnknown = "Résultat du transfert inconnu"
    override val transferOutcomeUnknownDetail =
        "L’appel s’est terminé avant la confirmation du transfert. Votre correspondant l’a peut-être effectué."
    override val transferRequested = "Transfert demandé…"
    override val transferAccepted = "Transfert accepté…"
    override val transferTrying = "Transfert : tentative…"
    override val transferRinging = "Transfert : sonnerie…"
    override fun transferringWithStatus(status: Int) = "Transfert en cours ($status)…"
    override val transferDone = "Transféré"
    override val transferFailed = "Échec du transfert"
    override fun transferFailedWith(inner: String) = "Échec du transfert ($inner)"
    override val activeNotOnSpeaker = "Actif (hors haut-parleur)"
    override val activeNotOnSpeakerDetail =
        "Cet appel est toujours connecté mais n’est pas relié à votre haut-parleur ni à votre micro : votre " +
            "correspondant n’entend rien. Basculez dessus ou mettez-le en attente."
    override val oneCallNotOnSpeaker = "Cet appel n’est pas sur le haut-parleur. Basculez dessus pour parler."
    override val noCallOnSpeakerHint = "Aucun appel n’est sur le haut-parleur. Basculez sur l’appel avec lequel vous voulez parler."

    override val keyStar = "étoile"
    override val keyPound = "dièse"
    override val engineStartingReason = "Le moteur téléphonique démarre."
    override val engineFailedReason = "Le moteur téléphonique n’a pas pu démarrer."
    override val engineStoppedReason = "Le moteur téléphonique est arrêté."
    override val addAccountFirst = "Ajoutez d’abord un compte."
    override fun maxCallsReached(max: Int) = "Maximum de $max appels atteint. Terminez d’abord un appel."

    override val historyMissed = "Manqué"
    override val historyNotAnswered = "Sans réponse"
    override val historyIncoming = "Entrant"
    override val historyOutgoing = "Sortant"
    override val notConnected = "Non connecté"
    override fun notConnectedWith(detail: String) = "Non connecté ($detail)"
    override fun historyAccountA11y(account: String) = "compte $account"
    override fun historyDurationA11y(duration: String) = "durée $duration"
    override val historyEncrypted = "chiffré"
    override val unknownTime = "Heure inconnue"
    override fun todayAt(time: String) = "Aujourd’hui à $time"
    override fun yesterdayAt(time: String) = "Hier à $time"
    override fun dateTime(year: Long, month: Int, day: Int, time: String) = "%02d/%02d/%04d %s".format(day, month, year, time)
    override val callBackFailedTitle = "Échec du rappel"
    override fun accountNotRegistered(title: String) = "Le compte « $title » n’est pas enregistré."
    override val historyEngineNotStarted = "Le moteur téléphonique n’est pas encore démarré."
    override val historyNotRecorded = "L’historique n’est pas enregistré car aucune base de données n’est configurée."
    override fun historyDatabaseFailed(path: String, reason: String) =
        "L’historique est désactivé car la base de données n’a pas pu être ouverte ($path) : $reason"

    override val noNetwork = "Pas de réseau"
    override val noNetworkDetail = "Pas de connexion réseau"
    override val registered = "Enregistré"
    override val registering = "Enregistrement…"
    override val registrationFailed = "Échec"
    override fun registrationFailedWith(status: Int) = "Échec : $status"
    override val notRegistered = "Non enregistré"
    override val unknown = "Inconnu"
    override val noticeOffline = "Pas de connexion réseau"
    override val noticeRejected = "Connexion refusée — vérifiez le nom d’utilisateur et le mot de passe"
    override val noticeNoAnswer = "Pas de réponse du serveur — vérifiez le VPN ou le pare-feu"
    override val couldNotReachServer = "Serveur injoignable"
    override fun noticeWillRetry(what: String) = "$what — nouvelle tentative automatique"

    override val stateIdle = "Inactif"
    override val stateRinging = "Sonnerie…"
    override val stateIncoming = "Appel entrant"
    override val stateConnecting = "Connexion…"
    override val stateOnHold = "En attente"
    override val stateHeldByRemote = "Mis en attente par le correspondant"
    override val stateNoAudio = "Pas d’audio"
    override val stateMuted = "Micro coupé"
    override val stateConnected = "Connecté"
    override val stateTransferred = "Transféré"
    override val stateMissed = "Appel manqué"
    override val stateConnectionLost = "Appel terminé — connexion perdue"
    override val stateBusy = "Occupé"
    override val stateDeclined = "Refusé"
    override val stateEnded = "Appel terminé"
    override fun stateFailedWith(status: Int, reason: String) = "Échec : $status${if (reason.isEmpty()) "" else " $reason"}"
}
