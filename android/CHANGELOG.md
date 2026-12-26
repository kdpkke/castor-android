# Castor Android changelog

Plain-language notes for each Android release. The Italian version follows the
English one.

## 2.6.1 — 2026-12-26

- The casting engine is the current one. 2.6.0 was packaged by mistake with an engine from November, without the Samsung fixes and the engine update announced below; install 2.6.1 to get them.
- The TV list keeps looking for TVs while it is open, so a TV turned on meanwhile appears by itself. The search stops when the list is closed.
- **Cast video** waits for the TV used last when it does not answer yet, and starts by itself once it is found. When it is not found, the TV list opens to choose another.
- A TV that is slow to answer is no longer left out of the list, and one that never answers no longer hides the others.
- The video cast last starts again from where it was left when you cast it again, also after closing Castor. If it does not start from there, it is cast from its beginning.
- Seeking on a Samsung TV no longer takes the video back to its beginning: a TV that needs long to move to another point is waited for, and one still busy with the last seek is asked again. Several quick taps on back or forward are sent as one seek.
- Seeking or changing the settings during a cast keeps the original file, with the subtitles inside it, on TVs that play it as it is.
- The time on screen moves every second instead of two or three seconds at a time.
- A video from the phone that is cast again right after stopping it is no longer reported as not found.
- When the network stops for a while, the picture quality is no longer lowered for a problem that is not the TV's.
- A Chromecast searched for several times in a short while is no longer missed because of a connection it had closed.

### Italiano

- Il motore di trasmissione è quello attuale. La 2.6.0 era stata pubblicata per errore con un motore di novembre, senza le correzioni Samsung e l'aggiornamento del motore annunciati qui sotto: per averli installa la 2.6.1.
- L'elenco delle TV continua a cercare finché è aperto, e una TV accesa nel frattempo compare da sola. La ricerca si ferma quando chiudi l'elenco.
- **Trasmetti sulla TV** aspetta l'ultima TV usata se non risponde ancora, e parte da solo appena viene trovata. Se non viene trovata, si apre l'elenco per sceglierne un'altra.
- Una TV lenta a rispondere non resta più fuori dall'elenco, e una che non risponde mai non nasconde più le altre.
- L'ultimo video trasmesso riparte da dove lo avevi lasciato quando lo trasmetti di nuovo, anche dopo aver chiuso Castor. Se da lì non parte, viene trasmesso dall'inizio.
- Lo spostamento su una TV Samsung non riporta più il video all'inizio: se la TV impiega molto a raggiungere il nuovo punto Castor la aspetta, e se è ancora occupata con lo spostamento precedente glielo chiede di nuovo. Più tocchi ravvicinati su indietro o avanti diventano un solo spostamento.
- Spostarsi o cambiare le impostazioni durante la trasmissione mantiene il file originale, con i sottotitoli che contiene, sulle TV che lo riproducono così com'è.
- Il tempo sullo schermo avanza ogni secondo, invece di due o tre secondi alla volta.
- Un video del telefono trasmesso di nuovo subito dopo averlo fermato non risulta più introvabile.
- Quando la rete si ferma per un po', la qualità non viene più abbassata per un problema che non è della TV.
- Una Chromecast cercata più volte in poco tempo non viene più persa per una connessione che la TV aveva chiuso.

## 2.6.0 — 2026-12-26

- Samsung TVs can pause, both original files and streams Castor converts, and resume from the same point.
- Seeking a converted stream on a Samsung TV works from the app and from the TV remote, without the network error the TV showed before.
- Resuming on a Samsung TV uses what Castor has already read, so the video is no longer paused or stopped again moments after Play.
- MP4 files with their index at the end now play on DLNA TVs that refused them as an unsupported format. Nothing is re-encoded.
- A receiver that refuses Pause twice is stopped where it is and resumed from there.
- Slow pages and slow phones no longer end with "No playable stream was found" while the ad blockers are still loading their filters or before the page has a player.
- A live cast whose link can no longer be renewed ends with an error instead of leaving a frozen picture on the TV.
- Updated the built-in browser to GeckoView 162.0.2, uBlock Origin 1.78.2 and AdGuard 5.6.4.15.
- Updated the casting engine to Castor 2.6.1, with steadier live streams and a more reliable recovery when the phone's hardware video encoder fails.
- Sharing the current debug log no longer sends an empty file.

### Italiano

- Le TV Samsung possono mettere in pausa, sia i file originali sia i flussi convertiti da Castor, e riprendere dallo stesso punto.
- Lo spostamento in un flusso convertito su una TV Samsung funziona dall'app e dal telecomando, senza l'errore di rete che la TV mostrava prima.
- La ripresa su una TV Samsung usa quello che Castor ha già letto, e il video non viene più rimesso in pausa o fermato pochi istanti dopo Play.
- I file MP4 con l'indice in fondo ora partono sulle TV DLNA che li rifiutavano come formato non supportato. Nulla viene ricodificato.
- Un ricevitore che rifiuta due volte la pausa viene fermato dove si trova e riprende da lì.
- Pagine lente e telefoni lenti non finiscono più con "nessun flusso riproducibile" mentre i blocchi pubblicitari stanno ancora caricando i filtri o prima che la pagina abbia un player.
- Un cast in diretta il cui link non si può più rinnovare termina con un errore invece di lasciare un'immagine ferma sulla TV.
- Browser integrato aggiornato a GeckoView 162.0.2, uBlock Origin 1.78.2 e AdGuard 5.6.4.15.
- Motore di trasmissione aggiornato a Castor 2.6.1, con dirette più stabili e un recupero più affidabile quando l'encoder video hardware del telefono si guasta.
- Condividendo il log di debug in corso non si invia più un file vuoto.

## 2.5.0 — 2026-12-12

- DLNA speakers that play sound only now receive the video's sound in a format they accept.
- Receivers without a pause of their own can be paused: Castor stops them where they are and resumes from the same point. On a speaker, resuming takes about a second.
- Skipping back or forward on a speaker is made from the sound Castor already read, in about a second.
- Several skips in a row move the cast once, to the last position. A pause pressed while Castor reloads the stream is kept.
- The position on screen moves at once to where you sent the cast, while Castor prepares it from there.
- Some LG TVs hold Play behind an on-screen message: Castor now waits up to 45 seconds before trying another format.
- Seeking in an original file that Castor forwards starts faster.
- Casting to a TV found in the last few minutes starts without searching again. Before saying the saved TV is not on the network, Castor searches a second time.
- A slow link shows a notice on the loading screen instead of looking stuck, and a link Castor already measured is not measured again.
- The debug log is one file per app start, and the debug screen offers the log of the last cast.

### Italiano

- Le casse DLNA che riproducono solo audio ora ricevono l'audio del video in un formato che accettano.
- I ricevitori senza pausa propria si possono mettere in pausa: Castor li ferma dove sono e riprende dallo stesso punto. Su una cassa la ripresa richiede circa un secondo.
- Avanti e indietro su una cassa usano l'audio che Castor ha già letto, in circa un secondo.
- Più salti di fila spostano la riproduzione una volta sola, all'ultima posizione. Una pausa premuta mentre Castor ricarica il flusso viene mantenuta.
- La posizione sullo schermo passa subito al punto scelto, mentre Castor prepara la riproduzione da lì.
- Alcune TV LG trattengono Play dietro un messaggio a schermo: ora Castor aspetta fino a 45 secondi prima di provare un altro formato.
- Il salto in un file originale inoltrato da Castor parte più in fretta.
- Il cast verso una TV trovata negli ultimi minuti parte senza una nuova ricerca. Prima di dire che la TV salvata non è sulla rete, Castor la cerca una seconda volta.
- Un link lento mostra un avviso nella schermata di caricamento invece di sembrare bloccato, e un link già misurato non viene misurato di nuovo.
- Il log di debug è un file per ogni avvio dell'app, e la schermata di debug propone il log dell'ultimo cast.

## 2.4.0 — 2026-12-08

- Chromecast retries with compatible TLS settings when the receiver rejects the first handshake.
- DLNA recovers when a TV refuses Play while switching streams after a seek.
- Samsung DLNA receivers can request separate SRT subtitles. When requested subtitles are embedded in a file, Castor can keep the original Matroska file or carry the selected text tracks in a new Matroska stream.
- Debug exports report the failed connection phase, playback retry, and subtitle delivery decision.
- Audio timestamps stay in order when Castor switches encoders while streaming MPEG-TS.
- The embedded browser can verify ad blocking even when a filter update removes one of its probe rules.

### Italiano

- Chromecast riprova con impostazioni TLS compatibili se il ricevitore rifiuta il primo handshake.
- DLNA può recuperare quando la TV rifiuta Play durante il cambio di flusso dopo un salto.
- I televisori Samsung via DLNA possono richiedere i sottotitoli SRT separati. Per le tracce interne, Castor può mantenere il file Matroska originale o trasferire le tracce testuali scelte in un nuovo flusso Matroska.
- Il file di log indica la fase di connessione fallita, i tentativi di riproduzione e il percorso scelto per i sottotitoli.
- I timestamp audio restano in ordine quando Castor cambia encoder durante uno stream MPEG-TS.
- Il browser integrato riesce a verificare il blocco pubblicitario anche se un aggiornamento rimuove una delle regole usate per la verifica.

## 2.3.0 — 2026-11-25

- HLS with MPEG-TS in PNG pixels (KWP1/kwLn or TIKTIKPX with a variable-length prefix).
- HLS with MPEG-TS in numbered PNG iTXt chunks, after the PNG IEND chunk, or in a WebP EXIF chunk.
- HLS with TIKTIKRAW or gzip-compressed TIKTIKTSGZ segments.

### Italiano

- HLS con MPEG-TS nei pixel PNG (KWP1/kwLn o TIKTIKPX con prefisso di lunghezza variabile).
- HLS con MPEG-TS in blocchi iTXt numerati di un PNG, dopo il blocco IEND del PNG o in un blocco EXIF di un WebP.
- HLS con segmenti TIKTIKRAW o TIKTIKTSGZ compressi con gzip.

## 2.2.4 — 2026-11-25

- Fixed playback from a list of web links when an earlier page returns an HTTP 404. Castor now closes the failed tab before opening the next link, so the old page cannot interrupt loading or supply the wrong playlist.

### Italiano

- Corretta la riproduzione da un elenco di link web quando una pagina restituisce un errore HTTP 404. Castor chiude la scheda fallita prima di aprire il link successivo, così la vecchia pagina non può interferire con il caricamento o proporre la playlist sbagliata.

## 2.2.3 — 2026-11-25

- **Direct DLNA playback for HTTPS links.** Some LG TVs reject a link when checking the file but can play it directly. With **Native** and **Download directly on the TV** enabled, Castor now answers the file check and redirects the TV to the original HTTPS link. If the TV also refuses the redirect, Castor can still relay the original file through the phone.
- **Playback settings during a cast.** Tap the sliders icon on the active cast card to change quality, subtitles or direct DLNA download where available. Saving a change restarts only the selected cast and resumes from the reported position when supported. Saving without changes keeps playback running.
- Tested with a TorBox Dolby Vision MP4 on an LG C1. The TV streamed from TorBox and continued playing after a seek to 12 minutes.

### Italiano

- **Riproduzione diretta dei link HTTPS via DLNA.** Alcune TV LG rifiutano il link durante il controllo iniziale del file, ma riescono a riprodurlo direttamente. Con **Nativa** e **Scarica direttamente sulla TV** attivi, Castor ora risponde al controllo e indirizza la TV al link HTTPS originale. Se la TV rifiuta anche il reindirizzamento, Castor può ancora inoltrare il file originale dal telefono.
- **Impostazioni durante il cast.** Tocca l’icona con i cursori nella scheda della trasmissione per cambiare qualità, sottotitoli o download diretto via DLNA, quando disponibile. Salvare una modifica riavvia solo il cast selezionato e riprende dalla posizione comunicata dal ricevitore, se supportato. Salvare senza modifiche lascia proseguire il video.
- Provato con un MP4 Dolby Vision di TorBox su una LG C1. La TV ha scaricato il film da TorBox e ha continuato a riprodurlo dopo un salto a 12 minuti.

## 2.2.2 — 2026-11-24

- Updated the in-app browser to GeckoView 161 and the FCast scanner's camera stack to CameraX 1.7.0.
- Updated Jetpack Compose and Lifecycle. Castor now uses Fragment 1.9.1 in place of the outdated version flagged by Google Play.
- Updated OkHttp to 5.5.1 and Connect Kotlin to 0.10.0, with a matching client generator. Updated the Android Gradle Plugin, Buf, the Protobuf Gradle plugin and the JVM test JSON library.
- Enabled R8 code optimization and obfuscation for the Google Play bundle.

### Italiano

- Aggiornato il browser integrato a GeckoView 161 e la gestione della fotocamera dello scanner FCast a CameraX 1.7.0.
- Aggiornati Jetpack Compose e Lifecycle. Castor usa ora Fragment 1.9.1 al posto della versione obsoleta segnalata da Google Play.
- Aggiornati OkHttp alla 5.5.1 e Connect Kotlin alla 0.10.0, con il generatore client corrispondente. Aggiornati anche Android Gradle Plugin, Buf, il plugin Gradle di Protobuf e la libreria JSON dei test JVM.
- Attivate l'ottimizzazione e l'offuscamento del codice con R8 per il bundle Google Play.

## 2.2.1 — 2026-11-24

- **Let a DLNA TV download the video directly.** In Native quality, enable **Download directly on the TV** in Playback settings to hand a compatible video link to the TV. The option starts off. If the TV refuses the link, Castor forwards the original file through the phone without re-encoding it, keeping its Dolby Vision metadata, audio tracks and subtitles.
- **The playback bar updates more often.** The engine refreshes the receiver's position roughly once a second during a cast and schedules the next read from the most recent request. This prevents skipped updates like those observed on the LG C1.
- **Starting another cast while the engine is stopping works reliably.** Castor waits for the old engine process to exit before starting its replacement. The in-app browser finishes the old navigation before falling back, and the engine preserves cancellation when joining an interrupted source read.
- The Android validation workflow gives the 16 KB emulator suite enough time to finish and uses a deterministic fixture for the browser's ad-blocking test.

### Italiano

- **La TV DLNA può scaricare il video direttamente.** In qualità Nativa, attiva **Scarica direttamente sulla TV** nelle impostazioni di riproduzione per passare alla TV un link video compatibile. L'opzione è disattivata di default. Se la TV rifiuta il link, Castor inoltra il file originale tramite il telefono senza ricodificarlo, conservando metadati Dolby Vision, tracce audio e sottotitoli.
- **La barra di avanzamento si aggiorna più spesso.** Il motore legge la posizione del ricevitore circa una volta al secondo durante il cast e programma la lettura successiva a partire dalla richiesta più recente. Questo elimina i salti di aggiornamento osservati sulla LG C1.
- **I cast richiesti durante l'arresto del motore partono regolarmente.** Castor aspetta che il vecchio processo sia terminato prima di avviarne un altro. Il browser integrato chiude la navigazione precedente prima di passare al ripiego, e il motore conserva l'annullamento quando attende che termini la lettura dall'origine.
- Il workflow di validazione Android dà alla suite sull'emulatore da 16 KB il tempo di concludersi e usa una pagina di prova deterministica per il test del blocco pubblicitario.

## 2.2.0 — 2026-11-23

- **Original videos keep their timeline.** In Native, Castor can send compatible, seekable videos from your Android device as the original file. Castor recovers Chromecast playback if it stays buffering after a seek. AirPlay confirms the new position on the TV and keeps a paused video paused. Compatible originals, including MKV, can keep their audio and subtitle tracks when the default audio track is later in the file.
- **FCast v3 can be selected after a QR pairing.** When Castor discovers a v3 receiver for the same TV, you can explicitly forget a QR pairing that requires encrypted v4 and use the discovered v3 receiver. FCast v3 is unencrypted.
- **Live streams recover from more encoder failures.** The engine prefers a segmented stream such as HLS for live casts. If hardware encoding fails, Castor retries in software. For a live stream it resumes at the live edge, and for an on-demand HLS video it uses the receiver’s position when available. Seeking no longer pauses playback just because the new stream is still preparing its first data. On Android devices with MediaCodec encoders, the software fallback uses a faster preset.
- **Subtitles are easier to read.** Chromecast enables a playlist’s subtitle track when it first becomes available and respects later changes you make on the TV. Generated subtitles carry a language label. Transcription uses Whisper Base by default, with a one-time download of about 148 MB. It produces shorter, two-line cues with fewer repeats and drops fewer words when the recognizer revises a sentence.
- **Wired networks and TV discovery.** Castor can install and start on Android devices without Wi-Fi hardware and search for TVs over the wired network. When a TV advertises several addresses, Castor prefers one it can reach on the local network.
- The casting engine incorporates upstream changes through `47fcf56`, including shared playback tracking for Chromecast, DLNA and Roku, clearer diagnostics and regression tests. The upstream stable release workflow now runs on demand.

### Italiano

- **I video originali mantengono l’intera timeline.** In modalità Nativa, Castor può inviare come file originali i video compatibili del dispositivo Android in cui è possibile spostarsi. Castor ripristina la riproduzione se Chromecast resta in caricamento dopo un salto. AirPlay verifica sulla TV la nuova posizione e mantiene in pausa i video già in pausa. I file originali compatibili, inclusi gli MKV, possono conservare le tracce audio e i sottotitoli anche quando l’audio predefinito si trova dopo la prima traccia.
- **FCast v3 si può scegliere anche dopo un’associazione QR.** Se Castor trova un ricevitore v3 per la stessa TV, puoi rimuovere esplicitamente l’associazione QR che richiede la cifratura v4 e usare il ricevitore v3 trovato in rete. FCast v3 è privo di cifratura.
- **Le dirette si riprendono dopo più tipi di guasto dell’encoder.** Il motore preferisce un flusso a segmenti come HLS per le dirette. Se la codifica hardware si interrompe, Castor riprova in software. Una diretta riparte dal punto in onda, mentre un video HLS on demand riparte dalla posizione comunicata dalla TV, se disponibile. Dopo un salto nella timeline, Castor evita una pausa aggiuntiva mentre il nuovo flusso prepara i primi dati. Sui dispositivi Android con encoder MediaCodec, il ripiego software usa un’impostazione più veloce.
- **Sottotitoli più leggibili.** Chromecast attiva la traccia sottotitoli della playlist quando diventa disponibile e rispetta le scelte successive fatte sulla TV. I sottotitoli generati indicano la lingua. La trascrizione usa di default Whisper Base, con un download iniziale di circa 148 MB. Mostra al massimo due righe brevi, con meno ripetizioni e meno parole perse quando il riconoscimento corregge una frase.
- **Rete via cavo e ricerca delle TV.** Castor si installa e si avvia anche sui dispositivi Android privi di hardware Wi-Fi e può cercare le TV dalla rete cablata. Quando una TV annuncia più indirizzi, Castor ne preferisce uno raggiungibile sulla rete locale.
- Il motore di trasmissione integra le modifiche upstream fino a `47fcf56`, tra cui la gestione condivisa della riproduzione per Chromecast, DLNA e Roku, diagnostica più chiara e test di regressione. Il workflow per importare le release stabili upstream ora parte su richiesta.

## 2.1.0 — 2026-11-18

- **Control a cast from the notification and the lock screen.** While a video plays on a TV, Castor's notification shows the video and the TV with Pause/Resume, the 10-second steps and **Stop casting**, and the lock screen shows the same controls. With several casts they act on the newest one.
- TVs whose Wi-Fi drops the network's search messages now also appear as DLNA TVs when they announce themselves as Chromecast, AirPlay or FCast: Castor asks each of those TVs directly for its DLNA receiver while it searches.
- Castor's notification is now in Italian too.
- A download link cast in Native to a DLNA TV now reaches it as the original file, keeping Dolby Vision and letting the TV seek in it; Castor used to convert it.
- FCast receivers play in Native too: Castor first hands them the original video and, if they cannot play it, serves its tracks itself.
- An FCast receiver that restarts as it takes a video, as the one for LG's webOS does, keeps Castor's controls: Castor connects to it again and follows the playback. Seeking in an original file now happens on the receiver itself, without Castor converting the video from that point.
- AirPlay works on older TVs such as an LG C1, which play a video handed as a file but not as a stream: Castor hands it again as a file when the TV cannot play the stream, and keeps doing so on that TV. On a C1 this shows Dolby Vision; newer TVs such as an LG C2 are unchanged.
- A saved TV that answers only questions asked of the whole network, as an LG C1 does, now shows its AirPlay and FCast receivers too.
- The FCast code scanner zooms, for a TV across the room: pinch the picture or tap 1×, 2×, 5× or 10× above the X. It also reads the camera in more detail.
- The casting engine now carries castor's newest core, ahead of its 2.6.0 release:
  - On a network where the phone has only an IPv6 address of its own, TVs are given an address they can reach.
  - Ending a cast on a DLNA TV stops only Castor's video, not something the TV moved on to, and a Roku stays on the channel you switched to.
  - A newer Chromecast cast keeps playing when an earlier one is cancelled while it loads.
  - Sound at a higher sample rate than TVs play is converted instead of sent as it is.
  - If the phone's hardware video encoder fails during a cast, Castor restarts the cast in software from where you were, or from the live edge of a live stream; this now also covers live streams the phone converts while reading them. On DLNA TVs fed MPEG-TS it still continues in the same stream, without the TV reloading. A hardware encoder that crashed or hung is still kept out of later casts until Castor's engine restarts; one that only refused a picture, such as a very small one, is tried again on the next cast.

### Italiano

- **Controlla il cast dalla notifica e dalla schermata di blocco.** Mentre un video va sulla TV, la notifica di Castor mostra il video e la TV con Pausa/Riprendi, i salti di 10 secondi e **Interrompi trasmissione**, e la schermata di blocco mostra gli stessi controlli. Con più cast agiscono sul più recente.
- Le TV il cui Wi-Fi scarta i messaggi di ricerca della rete compaiono ora anche come TV DLNA quando si annunciano come Chromecast, AirPlay o FCast: durante la ricerca Castor chiede direttamente a ciascuna di quelle TV il suo ricevitore DLNA.
- La notifica di Castor ora è anche in italiano.
- Un link di download trasmesso in Nativa a una TV DLNA le arriva ora come file originale, con il Dolby Vision e la possibilità di spostarsi nel video dalla TV; prima Castor lo convertiva.
- Anche i ricevitori FCast funzionano in Nativa: Castor prima gli passa il video originale e, se non riescono a riprodurlo, serve lui le sue tracce.
- Un ricevitore FCast che si riavvia quando riceve un video, come quello per webOS delle LG, resta controllabile da Castor: Castor si ricollega e segue la riproduzione. Spostarsi in un file originale ora avviene sul ricevitore stesso, senza che Castor converta il video da quel punto.
- AirPlay funziona anche sulle TV più vecchie come una LG C1, che riproducono un video passato come file ma non come flusso: se la TV non riesce a riprodurre il flusso, Castor glielo ripassa come file e continua così con quella TV. Su una C1 si vede in Dolby Vision; le TV più recenti come una LG C2 non cambiano.
- Una TV salvata che risponde solo alle domande rivolte a tutta la rete, come una LG C1, mostra ora anche i suoi ricevitori AirPlay e FCast.
- Lo scanner del codice FCast fa lo zoom, per una TV dall'altra parte della stanza: allarga l'immagine con due dita o tocca 1×, 2×, 5× o 10× sopra la X. Legge anche la fotocamera con più dettaglio.
- Il motore di trasmissione porta ora il core più recente di castor, prima della sua versione 2.6.0:
  - Su una rete in cui il telefono ha solo un indirizzo IPv6 proprio, le TV ricevono un indirizzo che possono raggiungere.
  - Chiudere un cast su una TV DLNA ferma solo il video di Castor, non quello a cui la TV è passata, e un Roku resta sul canale su cui sei passato.
  - Un cast Chromecast più recente continua quando uno precedente viene annullato mentre carica.
  - L'audio con una frequenza di campionamento più alta di quella che le TV riproducono viene convertito invece di essere inviato così com'è.
  - Se l'encoder video hardware del telefono si guasta durante un cast, Castor riavvia il cast in software da dove eri, o dal punto attuale di una diretta; ora vale anche per le dirette che il telefono converte mentre le legge. Sulle TV DLNA che ricevono MPEG-TS continua ancora nello stesso flusso, senza ricaricare la TV. Un encoder hardware andato in crash o bloccato resta escluso dai cast successivi finché il motore di Castor non si riavvia; uno che ha solo rifiutato un'immagine, per esempio molto piccola, viene riprovato al cast successivo.

## 2.0.0 — 2026-11-17

**Before updating:** Castor 2.0.0 is a new app for Android, `com.muratoreware.castorandroid`, ready for Google Play; 1.x was `io.github.stupside.castor`. It installs beside the old Castor instead of updating it, so choose your TV and settings again, then uninstall the old Castor. Later versions update 2.0.0 normally.

- **Now compatible with AirPlay and FCast v3.** Besides Chromecast, DLNA and Roku, Castor now casts to AirPlay TVs (Apple TV and TVs with AirPlay built in, such as LG webOS models) and to FCast receivers using version 3 of the FCast protocol.
- The TV picker lists each TV once with its IP address and the protocols it answers on. Selecting a TV opens those protocols with their ports, with Back below the choices.

- Cast different videos to different TVs at the same time. **Casts in progress** lists one row per TV and a last row, **Start a new cast in parallel**, that prepares a new cast while the others keep playing. With a single cast only that row shows, so the cast's controls stay on screen. The chosen row is highlighted; the controls below it and the buttons at the bottom act on it, and with several casts the buttons say which TV they control. The TV list marks the TVs already casting.
- Restart casting reloads the same source on the same TV. Videos resume from their last reported position, while live streams return to live.
- Live streams with a receiver playhead stuck for more than ten seconds restart automatically, including with the screen off. Paused streams, unknown positions and normal videos are excluded; consecutive unsuccessful recovery attempts are bounded.
- Conversions use the phone's hardware video encoder when it works. If it fails to start, dies or stops producing during a cast, Castor continues in software: on DLNA TVs fed MPEG-TS in the same stream, without the TV reloading; elsewhere from where the viewer was. A failed hardware encoder is not used again until Castor restarts.
- DLNA TVs receive finished files in Native unchanged, keeping every track and Dolby Vision signaling, and report whether they got the original file, its tracks or a conversion. On LG TVs seeking such a file now works, also while paused.
- The playback position stays right after a restart or an automatic recovery, and is no longer reported as zero when the TV stops. Seeking before where a restarted stream begins, or on a TV that refuses its own seek, prepares the stream again from that point; a Native original is never converted to seek.
- Cast to AirPlay TVs: Apple TVs and TVs with AirPlay built in, such as LG webOS models, are found on the network. The first cast to a TV that asks for pairing shows a PIN dialog; enter the PIN the TV displays, or ask it for a new one. Castor keeps the pairing on the phone.
- Cast to FCast receivers, found on the network or added by address.
- The protocol list of a TV says what a Native cast keeps on each one (the original file, its tracks, or a conversion) and recommends the one keeping the most. The engine judges this while it runs for a cast, and Castor remembers it, so a TV's verdicts appear once its protocols have been opened in the TV list during a cast.
- In Native, HDR and Dolby Vision files a Chromecast or AirPlay TV can fetch itself are handed to it unchanged: AirPlay TVs such as LG now show Dolby Vision. A TV that refuses the file gets Castor's stream instead.
- AirPlay TVs such as LG also keep Dolby Vision from MKV files, which Castor converts to HLS for them.
- A Native file the TV plays unchanged ends the cast as soon as the TV finishes it, instead of about 30 seconds later on DLNA TVs.
- Restarting or stopping a cast on a DLNA TV that already dropped the video, as LG TVs do, no longer fails with "Transition not available".
- A DLNA TV entered as an IP address with a port is read at that port, where its description is, instead of being searched for there.
- While a cast from a web page runs, **Show the page** opens that page in Castor, to check by hand whether its video still plays; **Hide the page** closes it.
- The engine now carries castor's current core: pause, resume and seek use castor's own controls, and the TV's position arrives with the cast's status instead of being asked for every second. Seeking a file the TV plays unchanged moves the TV itself, so Dolby Vision stays; any other stream is prepared again from the new position. Restart and the automatic restart of stalled live streams work as before, and a video restarted while paused stays paused.
- TVs whose Wi-Fi drops the network's search messages still appear. Every search also asks the saved TV's address directly on each protocol, and **Find this TV’s protocols** does the same for an IP address typed in **Enter a TV address**.

- Reopening the same webpage for another cast loads it again after the previous player closed, instead of leaving a blank browser with an endless loading message. Retrying a page that is still open preserves the player's state.
- A saved Chromecast remains discoverable when multicast announcements disappear: Castor verifies its receiver UUID and open Cast port at the saved address. Offline receivers and reused addresses stay hidden.
- Live streams that cannot play in Native automatically retry in Optimized. The app shows the change without overwriting the saved quality; finite videos retain strict Native playback.
- Pause is temporarily unavailable while a seek is being applied. It becomes available again after the seek, without cancelling the pending request or locking the controls.
- Embedded pages allow inline frames required by widgets such as Cloudflare Turnstile, while retaining ad blocking, popup refusal and local-file restrictions.
- Native Chromecast downloads use indexed HLS fragments while the source arrives, preserving video/audio. Seeking outside the TV's available window prepares a new portion from the requested position, keeping the old playback available until ready and preserving pause. The app keeps the complete video's timeline; the TV's timer may show time within the new portion. Source access and segment/keyframe boundaries still constrain seeking. Pausing this finite playback does not finish the cast because segment requests stop.
- A failed playback command cancels the current held gesture. Controls recover automatically without dismissing the error, so they remain usable while the video continues.
- Seeking holds the current picture before preparing or verifying the requested position on receivers with pause support. The previous portion cannot keep playing while a failed receiver seek falls back to source preparation; a preparation failure restores its previous pause state.
- Chromecast recovers finite HLS playback stuck buffering at the start after a large seek. It waits for the receiver to start, tries one small recovery seek when media is available, and reports failure if the player remains stuck.
- Chromecast's initial IDLE/loading state is allowed while the new media session is being assigned. Explicit playback failures and ended sessions still fail; a loading state is not treated as a refusal.
- Control playback from the app: pause/resume, timeline, and circular ten-second back/forward arrows. Hold an arrow to keep seeking; release it to stop. Controls use the TV's reported state and capabilities, and a failed command does not end the cast.
- Pause is temporarily unavailable while a seek is in progress. Pressing it can no longer cancel an unfinished seek and leave playback controls waiting on conflicting commands.
- Embedded inline frames needed by verification widgets can load while ad blocking and popup protection stay enabled.
- Seeking or reconnecting to a video still downloading resumes at the requested byte instead of restarting from the beginning. Positions beyond the downloaded portion wait for data; initial playback continues to follow the growing stream.
- Chromecast Native playback tries the original video and audio before declaring them incompatible. Generic receiver defaults no longer prevent HEVC Main10, HDR or surround playback from reaching the TV; the receiver's playback verdict decides. Optimized conversion remains unchanged.
- Embedded webpages handle horizontal and vertical swipes without scrolling the surrounding app. Gestures outside the webpage still scroll Castor.
- HDR conversion resizes frames in its first color-conversion pass, reducing the work needed when a 4K source must be encoded for an HD receiver.
- Replace numeric quality presets with Native and Optimized, with immediate explanations in English and Italian. Native preserves video/audio without re-encoding or automatic stream changes; incompatible sources offer Optimized. Native subtitles use source captions only.
- Choose a video from Android storage or share one directly to Castor. Files stay in place and do not need a full copy before casting.
- Automatic detects extensionless video downloads from server headers and starts progressive delivery through the phone.
- Removed the retired external browser extension settings and pairing gateway. Embedded webpage extraction and ad blocking remain available.
- Updated the shared casting engine to Castor 2.5.0.
- Every TV in the picker offers FCast. A receiver that announces itself on the network is used directly; otherwise scan the QR code shown by FCast Receiver with the camera. The pairing belongs to that TV, and a code that asks for the encrypted version 4 of the protocol is refused instead of being used unencrypted.
- The casting engine and its notification run only while a cast does: from the moment a cast is asked, through its pairing, until the last cast ends, and stop by themselves about 15 seconds after. Finding TVs, at start or in the TV list, no longer starts the engine: Castor searches the network itself.
- FCast receivers now get HLS under the name their player accepts, so the picture starts instead of the receiver staying on its idle screen while the cast gives up after 30 seconds.
- An AirPlay receiver that answers pairing with a malformed key is now refused with an error. Before, such an answer could stop the casting engine and end the casts in progress.
- Casting a web page now also finds a video the page's player loads through a service worker, as some live players do. For such a video Castor repeats where the request comes from, but not cookies or headers the page adds by itself: a stream that depends on those still cannot be cast.
- A bell beside the menu collects what Castor has to tell you, with a red dot while something is unread and a shake when the app opens with news waiting. When a new release appears on GitHub, the bell offers it: its page shows what changed, closes with **Not now**, and with **Update now** Castor downloads the release, also while it is in the background, checks it against the release's checksum and hands it to Android to install. Android asks once to allow Castor to install apps, and may ask to confirm the installation; installing closes Castor, so an update downloaded during a cast waits for the cast to end. Only the release build installed outside Google Play looks for updates.
- While Android optimizes Castor's battery use, a yellow warning under the header says that the stream can freeze or lose quality in the background. Tapping it opens Android's question to stop the optimization for Castor; the warning goes away once it is stopped.
- When a web page's player waits for a tap, Castor starts it: after a few seconds without a stream it taps the middle of the page's largest player, as you would, or clicks the player's play control when the page is not on screen, and tries again a couple of times. A video that already plays is left alone, a link is never tapped, and the page cannot be taken elsewhere just after the tap.
- A TV keeps its own name whichever protocol you choose, FCast included, and the protocol with its address and port shows beneath it, also during a cast.
- An AirPlay TV already playing a live stream that asks Castor for a playlist it could not fetch no longer ends the cast at once: the cast ends only if the TV itself gives up with an error. Before, an LG could stop after a few seconds with "the receiver could not fetch … itself".
- **Debug mode** in the menu writes what Castor does to `Download/Castor/castor-debug.txt`, with the phone's model, chip and Android version at the top. Turn it on, repeat what went wrong, then **Share log** sends the file. The log includes the addresses of the pages, videos and TVs used, and leaves the phone only when you share it.
- Castor starts in Italian on a phone set to Italian and in English on any other. **App language** in the menu still switches it, and marks the phone's language.

### Italiano

**Prima di aggiornare:** Castor 2.0.0 per Android è una nuova app, `com.muratoreware.castorandroid`, pronta per Google Play; la 1.x era `io.github.stupside.castor`. Si installa accanto al vecchio Castor invece di aggiornarlo: scegli di nuovo TV e impostazioni, poi disinstalla il vecchio Castor. Le versioni successive aggiornano la 2.0.0 normalmente.

- **Ora compatibile con AirPlay e FCast v3.** Oltre a Chromecast, DLNA e Roku, Castor ora trasmette alle TV AirPlay (Apple TV e TV con AirPlay integrato, come i modelli LG webOS) e ai ricevitori FCast che usano la versione 3 del protocollo FCast.
- La ricerca mostra ogni TV una sola volta con il suo IP e i protocolli su cui risponde. Selezionandola si apre la pagina dei protocolli con le loro porte, con Indietro sotto le opzioni.

- Trasmetti video diversi su TV diverse contemporaneamente. **Trasmissioni in corso** elenca una riga per ogni TV e un’ultima riga, **Esegui nuovo cast in parallelo**, che prepara una nuova trasmissione mentre le altre continuano. Con una sola trasmissione resta solo quella riga, così i comandi restano sullo schermo. La riga scelta è evidenziata; i comandi sotto e i pulsanti in basso agiscono su quella, e con più trasmissioni i pulsanti dicono quale TV comandano. L’elenco delle TV segna quelle che stanno già trasmettendo.
- Riavvia trasmissione ricarica la stessa sorgente sulla stessa TV. I video riprendono dall’ultima posizione rilevata; le dirette tornano al punto live.
- Le dirette con posizione ferma sulla TV per oltre dieci secondi vengono riavviate automaticamente, anche a schermo spento. Sono esclusi pausa, posizione sconosciuta e video normali; i recuperi consecutivi senza successo sono limitati.
- Le conversioni usano l'encoder video hardware del telefono quando funziona. Se non parte, si interrompe o smette di produrre durante una trasmissione, Castor continua in software: sulle TV DLNA che ricevono MPEG-TS nello stesso flusso, senza ricaricare la TV; altrove dal punto in cui si trovava lo spettatore. Un encoder hardware fallito non viene riusato fino al riavvio di Castor.
- Le TV DLNA ricevono i file finiti in Nativa senza modifiche, con tutte le tracce e il segnale Dolby Vision, e indicano se hanno ricevuto il file originale, le sue tracce o una conversione. Sulle TV LG lo spostamento in questi file ora funziona, anche in pausa.
- La posizione resta corretta dopo un riavvio o un recupero automatico e non viene più indicata come zero quando la TV si ferma. Uno spostamento prima dell'inizio di un flusso riavviato, o su una TV che rifiuta il proprio seek, prepara di nuovo il flusso da quel punto; un originale in Nativa non viene mai convertito per spostarsi.
- Trasmetti alle TV AirPlay: le Apple TV e le TV con AirPlay integrato, come i modelli LG webOS, vengono trovate in rete. Il primo cast verso una TV che chiede l'abbinamento apre una finestra per il PIN: inserisci quello mostrato dalla TV, oppure chiedine uno nuovo. Castor conserva l'abbinamento sul telefono.
- Trasmetti ai ricevitori FCast, trovati in rete o aggiunti per indirizzo.
- L'elenco dei protocolli di una TV indica cosa mantiene una trasmissione Nativa su ciascuno (il file originale, le sue tracce o una conversione) e consiglia quello che mantiene di più. Lo valuta il motore mentre è attivo per una trasmissione e Castor lo ricorda, quindi le valutazioni di una TV compaiono dopo averne aperto i protocolli nell’elenco delle TV durante una trasmissione.
- In Nativa i file HDR e Dolby Vision che una TV Chromecast o AirPlay può scaricare da sé le arrivano senza modifiche: le TV AirPlay come le LG ora mostrano il Dolby Vision. Se la TV rifiuta il file, riceve il flusso di Castor.
- Le TV AirPlay come le LG mantengono il Dolby Vision anche dai file MKV, che Castor converte in HLS per loro.
- Un file Nativo che la TV riproduce senza modifiche chiude la trasmissione appena la TV lo finisce, invece di circa 30 secondi dopo sulle TV DLNA.
- Riavviare o fermare una trasmissione su una TV DLNA che ha già abbandonato il video, come fanno le TV LG, non fallisce più con "Transition not available".
- Una TV DLNA inserita come indirizzo IP con la porta viene letta su quella porta, dove si trova la sua descrizione, invece di esservi cercata.
- Durante una trasmissione da una pagina web, **Mostra la pagina** apre quella pagina in Castor, per controllare a mano se il suo video si vede ancora; **Nascondi la pagina** la chiude.
- Il motore porta il core attuale di castor: pausa, ripresa e spostamento usano i comandi di castor, e la posizione della TV arriva con lo stato della trasmissione invece di essere chiesta ogni secondo. Spostarsi in un file che la TV riproduce senza modifiche fa muovere la TV stessa, così il Dolby Vision resta; ogni altro flusso viene preparato di nuovo dalla nuova posizione. Il riavvio e il riavvio automatico delle dirette bloccate funzionano come prima, e un video riavviato in pausa resta in pausa.
- Compaiono anche le TV il cui Wi-Fi perde i messaggi di ricerca della rete. Ogni ricerca interroga direttamente, su ogni protocollo, l’indirizzo della TV salvata, e **Trova i protocolli di questa TV** fa lo stesso con un indirizzo IP scritto in **Inserisci l’indirizzo della TV**.

- Riaprire la stessa pagina per un altro cast la carica nuovamente dopo la chiusura del player precedente, evitando il browser nero con caricamento infinito. Riprovare una pagina ancora aperta mantiene lo stato del player.
- L’ultima Chromecast salvata resta rilevabile quando spariscono gli annunci multicast: Castor verifica UUID del ricevitore e porta Cast aperta all’indirizzo salvato. TV offline e indirizzi riutilizzati restano nascosti.
- Le dirette che non possono essere trasmesse in Nativa vengono ritentate automaticamente in Ottimizzata. L’app segnala il cambio senza modificare la qualità salvata; i video finiti mantengono la modalità Nativa rigorosa.
- Pausa resta temporaneamente disabilitata mentre si applica uno spostamento e torna disponibile al termine, senza annullare la richiesta in corso o bloccare i controlli.
- Le pagine integrate consentono i frame inline necessari a widget come Cloudflare Turnstile, mantenendo blocco pubblicità, rifiuto dei popup e restrizioni sui file locali.
- I download in Nativa su Chromecast usano frammenti HLS indicizzati mentre arriva la sorgente, mantenendo video/audio. Uno spostamento fuori dall’intervallo disponibile sulla TV prepara una nuova porzione dal punto richiesto: la vecchia riproduzione resta disponibile fino a quando è pronta e la pausa viene conservata. L’app mantiene la barra temporale del video completo; il timer della TV può indicare il tempo nella nuova porzione. Restano i limiti di accesso alla sorgente e dei confini dei frammenti/fotogrammi chiave. La pausa non conclude il cast quando cessano le richieste dei frammenti.
- Un comando di riproduzione fallito interrompe la pressione prolungata in corso. I controlli si ripristinano automaticamente senza dover chiudere l’errore e restano utilizzabili mentre il video continua.
- Lo spostamento ferma la scena prima di preparare o verificare il punto richiesto, sui ricevitori che supportano la pausa. La porzione precedente non continua a riprodursi mentre un seek fallito passa alla preparazione dalla sorgente; se questa fallisce viene ripristinato lo stato di pausa precedente.
- Chromecast recupera la riproduzione HLS finita che resta in caricamento all’inizio dopo un salto grande. Attende l’avvio della TV, prova un solo piccolo spostamento di recupero quando i dati sono disponibili e segnala un errore se il player rimane bloccato.
- Lo stato iniziale IDLE/caricamento di Chromecast viene atteso mentre si crea la nuova sessione video. Gli errori espliciti e le sessioni terminate restano segnalati; il caricamento iniziale non viene interpretato come un rifiuto.
- Controlla la riproduzione dall’app: pausa/ripresa, barra temporale e frecce circolari per andare avanti o indietro di dieci secondi. Tieni premuta una freccia per continuare a spostarti e rilasciala per fermarti. I comandi seguono stato e capacità della TV; un comando fallito non interrompe il cast.
- Pausa è temporaneamente indisponibile durante uno spostamento nel video. La sua pressione non annulla più un seek incompleto lasciando i controlli in attesa di comandi incompatibili.
- I frame inline richiesti dai widget di verifica possono caricarsi, mantenendo attivi il blocco pubblicità e la protezione dai popup.
- Lo spostamento nel video e le riconnessioni durante il download riprendono dal byte richiesto, invece di ricominciare da capo. Le posizioni non ancora scaricate attendono i dati; la riproduzione iniziale continua a seguire il flusso in crescita.
- In modalità Nativa, Chromecast prova video e audio originali prima di dichiararli incompatibili. I limiti generici del ricevitore non bloccano più a priori HEVC Main10, HDR e audio multicanale: decide la risposta effettiva della TV. La conversione Ottimizzata mantiene il comportamento precedente.
- Le pagine integrate gestiscono lo scorrimento orizzontale e verticale senza spostare l’app. I gesti fuori dalla pagina continuano a scorrere Castor.
- La conversione HDR ridimensiona i fotogrammi nel primo passaggio colore, riducendo il lavoro quando un video 4K deve essere convertito per un ricevitore HD.
- Le modalità Nativa e Ottimizzata sostituiscono i limiti numerici, con spiegazioni immediate in inglese e italiano. Nativa mantiene video e audio senza ricodifiche o cambi automatici di flusso; se serve una conversione, propone Ottimizzata. In modalità Nativa i sottotitoli provengono solo dalla sorgente.
- Scegli un video dal dispositivo o condividilo direttamente con Castor. Il file resta nella posizione originale, senza copiarlo interamente prima di trasmettere.
- Automatico riconosce i download video senza estensione dagli header del server e usa la trasmissione progressiva dal telefono.
- Rimossi le impostazioni e il collegamento per l’estensione esterna del browser, ormai ritirata. Restano disponibili l’estrazione dalle pagine e il blocco della pubblicità.
- Motore di trasmissione aggiornato a Castor 2.5.0.
- Ogni TV del selettore offre FCast. Un ricevitore che si annuncia in rete viene usato direttamente; altrimenti si inquadra con la fotocamera il codice QR mostrato da FCast Receiver. L’associazione appartiene a quella TV, e un codice che chiede la versione 4 cifrata del protocollo viene rifiutato invece di essere usato in chiaro.
- Il motore di trasmissione e la sua notifica restano attivi solo mentre c’è una trasmissione: da quando la chiedi, durante l’associazione, fino alla fine dell’ultima, e si fermano da soli circa 15 secondi dopo. Cercare le TV, all’avvio o nell’elenco delle TV, non avvia più il motore: Castor cerca da solo nella rete.
- I ricevitori FCast ora ricevono l’HLS con il nome che il loro riproduttore accetta: l’immagine parte, invece di restare sulla schermata di attesa mentre il cast rinuncia dopo 30 secondi.
- Un ricevitore AirPlay che risponde all’abbinamento con una chiave malformata ora viene rifiutato con un errore. Prima una risposta del genere poteva fermare il motore di trasmissione e chiudere i cast in corso.
- Il cast di una pagina web ora trova anche il video che il player della pagina scarica tramite un service worker, come fanno alcuni player di dirette. Per questi video Castor ripete la provenienza della richiesta, ma non i cookie né le intestazioni che la pagina aggiunge da sé: uno stream che ne dipende continua a non poter essere trasmesso.
- Una campanella accanto al menu raccoglie quello che Castor deve comunicarti, con un pallino rosso finché qualcosa non è letto e uno scuotimento quando l’app si apre con novità in attesa. Quando su GitHub esce una nuova release, la campanella la propone: la sua pagina mostra le novità, si chiude con **Non ora**, e con **Aggiorna ora** Castor scarica la release, anche in background, la controlla con il checksum della release e la passa ad Android per l’installazione. Android chiede una volta di consentire a Castor di installare app e può chiedere di confermare l’installazione; l’installazione chiude Castor, quindi un aggiornamento scaricato durante una trasmissione aspetta che finisca. Cerca aggiornamenti solo la build di release installata fuori da Google Play.
- Finché Android ottimizza l’uso della batteria di Castor, un avviso giallo sotto l’intestazione dice che lo stream può bloccarsi o perdere qualità in background. Toccandolo si apre la richiesta di Android per disattivare l’ottimizzazione per Castor; disattivata quella, l’avviso sparisce.
- Quando il player di una pagina web aspetta un tocco, Castor lo avvia: dopo qualche secondo senza stream tocca il centro del player più grande della pagina, come faresti tu, oppure fa clic sul pulsante play del player se la pagina non è sullo schermo, e riprova un paio di volte. Un video che sta già andando non viene toccato, un link non viene mai toccato e subito dopo il tocco la pagina non può portare altrove.
- Una TV mantiene il proprio nome qualunque protocollo si scelga, FCast compreso, e sotto compaiono il protocollo con indirizzo e porta, anche durante una trasmissione.
- Una TV AirPlay che sta già riproducendo una diretta e chiede a Castor una playlist che non è riuscita a scaricare non fa più chiudere subito la trasmissione: finisce solo se la TV stessa rinuncia con un errore. Prima una LG poteva fermarsi dopo pochi secondi con «the receiver could not fetch … itself».
- **Modalità debug** nel menu scrive quello che fa Castor in `Download/Castor/castor-debug.txt`, con in cima modello, chip e versione Android del telefono. Attivala, rifai quello che non ha funzionato, poi **Condividi log** invia il file. Il log contiene gli indirizzi delle pagine, dei video e delle TV usati, ed esce dal telefono solo quando lo condividi.
- Castor parte in italiano su un telefono impostato in italiano e in inglese su tutti gli altri. **Lingua dell’app** nel menu permette ancora di cambiarla e indica la lingua del telefono.

## 1.3.0 — 2026-10-27

### Casting
- While a video plays, Castor follows the speed of the TV's Wi-Fi: it sends a
  lighter picture when the connection slows down and a better one again after
  a good stretch.
- If a cast had to fall back to a less suitable link, Castor tries the better
  one again after a while of smooth playback and resumes where it was.
- On DLNA TVs, seeking with the TV's remote now works when Castor sends the
  video as a single stream with a known length and no generated subtitles.
- A TV left paused for a long time no longer loses the connection and starts
  the video over.
- The end of a video is no longer cut short: Castor waits for the TV to play
  what it has already received.
- When a page offers several links, the one whose sound is in your language
  is tried first.
- Subtitles reach every DLNA TV, Samsung included, in the standard way.

### Under the hood
- Updated to the Castor 2.4.0 casting engine.

---

## 1.3.0 — 27/10/2026 (italiano)

### Trasmissione
- Mentre un video va avanti, Castor segue la velocità del Wi-Fi della TV:
  manda un'immagine più leggera quando la connessione rallenta e di nuovo una
  migliore dopo un tratto senza problemi.
- Se una trasmissione ha dovuto ripiegare su un link meno adatto, dopo un po'
  di riproduzione regolare Castor riprova quello migliore e riprende da dove
  era.
- Sulle TV DLNA ora ci si può spostare nel video con il telecomando della TV,
  quando Castor invia il video come flusso unico di durata nota e senza
  sottotitoli generati.
- Una TV lasciata a lungo in pausa non perde più la connessione e non
  ricomincia il video dall'inizio.
- La fine di un video non viene più tagliata: Castor aspetta che la TV
  riproduca quello che ha già ricevuto.
- Quando una pagina offre più link, viene provato per primo quello con l'audio
  nella tua lingua.
- I sottotitoli arrivano a tutte le TV DLNA, Samsung comprese, nel modo
  standard.

### Dietro le quinte
- Aggiornato al motore di trasmissione di Castor 2.4.0.

---

## 1.2.1 — 2026-10-23

### Casting
- A live stream whose access expires right after the cast starts is now
  renewed reliably. Before, Castor could fail to reopen the page and stop the
  cast for good.

### Under the hood
- Up to date with Castor 2.3.0; the casting engine is the same as in 1.2.0.

---

## 1.2.1 — 23/10/2026 (italiano)

### Trasmissione
- Una diretta il cui accesso scade subito dopo l'avvio della trasmissione ora
  viene rinnovata in modo affidabile. Prima Castor poteva non riuscire a
  riaprire la pagina e interrompere la trasmissione per sempre.

### Dietro le quinte
- Allineato a Castor 2.3.0; il motore di trasmissione è lo stesso della 1.2.0.

---

## 1.2.0 — 2026-10-22

### Cast from Firefox
- Works with the new **Castor extension for Firefox** on this phone: a beaver
  appears on the videos you watch in Firefox; tap it, choose your TV and the
  quality, and Castor sends the video.
- The first time, Castor asks in a notification whether Firefox may cast. Tap
  **Allow**. If you open Castor instead, it asks the same question there.
- **Browser extension** in the menu shows how many browsers you allowed and
  removes their permission with one tap.
- Keep Castor open while you cast from Firefox. If it is closed, the extension
  offers to open it.

### Casting
- When a TV accepts a video in more than one way, Castor keeps the picture as
  it is and converts only the sound if needed: less work for the phone and the
  original picture quality.
- FLV videos are recognized straight away.

### Under the hood
- Updated to the Castor 2.1 casting engine, including the fixes for HLS streams
  and for Stop that 1.1.0 carried on its own.

---

## 1.2.0 — 22/10/2026 (italiano)

### Trasmettere da Firefox
- Funziona con la nuova **estensione Castor per Firefox** su questo telefono:
  sui video che guardi in Firefox compare un castoro; toccalo, scegli la TV e
  la qualità, e Castor invia il video.
- La prima volta Castor chiede con una notifica se Firefox può trasmettere.
  Tocca **Consenti**. Se invece apri Castor, la stessa domanda compare lì.
- **Estensione del browser** nel menu mostra quanti browser hai autorizzato e
  revoca il loro permesso con un tocco.
- Lascia Castor aperto mentre trasmetti da Firefox. Se è chiuso, l'estensione
  propone di aprirlo.

### Trasmissione
- Quando una TV accetta un video in più modi, Castor lascia l'immagine com'è e
  converte solo l'audio se serve: meno lavoro per il telefono e la qualità
  d'immagine originale.
- I video FLV vengono riconosciuti subito.

### Dietro le quinte
- Aggiornato al motore di trasmissione Castor 2.1, con le correzioni per le
  dirette HLS e per Stop che la 1.1.0 aveva incluso per conto suo.

---

## 1.1.0 — 2026-10-22

**Before updating:** this version is signed with a new key. Uninstall Castor
1.0.0 first, then install 1.1.0. Uninstalling removes your saved TV, language,
appearance and playback settings; choose them again once. Later updates will
install normally.

### Ad-free page player
- Web pages now open in a built-in Firefox-based player with **uBlock Origin**
  and **AdGuard** switched on. Pop-ups and ad pages no longer replace the video.
- Ads are never sent to your TV: only videos the page really plays are cast.
- If Castor does not find the video, the page stays open. Press Play in the page,
  then tap **Cast video** again, without reloading.
- Page errors are explained clearly, in English or Italian.

### Finding your TV
- TVs connected to your phone's **hotspot** are found, and TVs on your home Wi-Fi
  stay visible while the hotspot is on.
- Your last TV is shown first, with the others under **Other TVs**.
- When you open the app, Castor checks that your saved TV is still on the
  network. If it is not, it tells you instead of trying to cast to it.
- A TV is recognized even after it changes address, for example after a restart.

### Casting
- Pressing **Stop** no longer shows an error.
- More live streams play, including some that were refused before.
- If you reopen Castor while it is casting, you see that cast and can stop it.
- The app no longer stops casting after a short slowdown of the phone.

### Settings
- **Native quality** is the default: the TV gets the video's own resolution.
- Settings have a **Save** button. If you close them with unsaved changes,
  Castor asks whether to save them.
- Language, appearance, TV and playback settings are kept when you close the app.

### Under the hood
- Updated to the Castor 2.0.0 casting engine.
- The app is larger than 1.0.0 because it includes its own browser engine.

---

## 1.1.0 — 22/10/2026 (italiano)

**Prima di aggiornare:** questa versione è firmata con una chiave nuova.
Disinstalla prima Castor 1.0.0, poi installa la 1.1.0. Disinstallando perdi TV,
lingua, aspetto e impostazioni di riproduzione salvati: andranno scelti di nuovo
una volta. I prossimi aggiornamenti si installeranno normalmente.

### Lettore delle pagine senza pubblicità
- Le pagine web si aprono in un lettore integrato basato su Firefox, con
  **uBlock Origin** e **AdGuard** attivi. Popup e pagine pubblicitarie non
  sostituiscono più il video.
- Le pubblicità non arrivano mai alla TV: viene trasmesso solo il video che la
  pagina riproduce davvero.
- Se Castor non trova il video, la pagina resta aperta: avvia il video nella
  pagina e tocca di nuovo **Trasmetti sulla TV**, senza ricaricarla.
- Gli errori delle pagine sono spiegati chiaramente, in italiano o in inglese.

### Trovare la TV
- Vengono trovate anche le TV collegate all'**hotspot** del telefono, e quelle
  sul Wi-Fi di casa restano visibili mentre l'hotspot è acceso.
- L'ultima TV usata compare per prima, le altre sotto **Altre TV**.
- All'apertura Castor controlla che la TV salvata sia ancora in rete; se non c'è,
  lo dice invece di provare a trasmettere.
- Una TV viene riconosciuta anche dopo che cambia indirizzo, per esempio dopo un
  riavvio.

### Trasmissione
- Premere **Stop** non mostra più un errore.
- Più dirette vengono riprodotte, comprese alcune rifiutate in precedenza.
- Se riapri Castor mentre sta trasmettendo, vedi la trasmissione in corso e puoi
  fermarla.
- L'app non interrompe più la trasmissione per un breve rallentamento del
  telefono.

### Impostazioni
- La **Qualità nativa** è il valore predefinito: la TV riceve il video alla sua
  risoluzione originale.
- Le impostazioni hanno il pulsante **Salva**. Se le chiudi con modifiche non
  salvate, Castor chiede se vuoi salvarle.
- Lingua, aspetto, TV e impostazioni di riproduzione restano salvate alla
  chiusura dell'app.

### Dietro le quinte
- Aggiornato al motore di trasmissione Castor 2.0.0.
- L'app è più grande della 1.0.0 perché include un proprio motore browser.

## 1.0.0 — 2026-10-19

First stable release: casting from the phone without a PC, English and Italian,
light and dark appearance, native quality and subtitles.
