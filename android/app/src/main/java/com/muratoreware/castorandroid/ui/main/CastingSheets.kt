package com.muratoreware.castorandroid.ui.main

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import castor.v1.DeviceOuterClass.DeviceType
import com.muratoreware.castorandroid.FCastQr
import com.muratoreware.castorandroid.R
import com.muratoreware.castorandroid.theme.*
import java.util.Locale

@Composable
internal fun AppLanguagePicker(
  selected: AppLanguage,
  dismiss: () -> Unit,
  select: (AppLanguage) -> Unit,
) {
  GlassSheet(dismiss) {
    Column(
      Modifier.fillMaxWidth()
        .verticalScroll(rememberScrollState())
        .padding(horizontal = 24.dp)
        .padding(bottom = 28.dp),
      verticalArrangement = Arrangement.spacedBy(18.dp),
    ) {
      Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
          stringResource(R.string.app_language),
          style = MaterialTheme.typography.headlineMedium,
          modifier = Modifier.weight(1f),
        )
        IconButton(onClick = dismiss, modifier = Modifier.glassMaterial(RoundedCornerShape(50))) {
          CastIcon(R.drawable.ic_close, stringResource(R.string.close))
        }
      }
      Text(
        stringResource(R.string.language_help),
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
      )
      Column(Modifier.selectableGroup(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        AppLanguage.entries.forEach { language ->
          AppChoiceRow(
            selected == language,
            language.nativeName,
            if (language == AppLanguage.system()) stringResource(R.string.language_default)
            else null,
          ) {
            select(language)
          }
        }
      }
    }
  }
}

internal fun themeLabel(theme: AppTheme): Int =
  when (theme) {
    AppTheme.System -> R.string.theme_system
    AppTheme.Light -> R.string.theme_light
    AppTheme.Dark -> R.string.theme_dark
  }

@Composable
internal fun AppThemePicker(selected: AppTheme, dismiss: () -> Unit, select: (AppTheme) -> Unit) {
  GlassSheet(dismiss) {
    Column(
      Modifier.fillMaxWidth()
        .verticalScroll(rememberScrollState())
        .padding(horizontal = 24.dp)
        .padding(bottom = 28.dp),
      verticalArrangement = Arrangement.spacedBy(18.dp),
    ) {
      Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
          stringResource(R.string.appearance),
          style = MaterialTheme.typography.headlineMedium,
          modifier = Modifier.weight(1f),
        )
        IconButton(onClick = dismiss, modifier = Modifier.glassMaterial(RoundedCornerShape(50))) {
          CastIcon(R.drawable.ic_close, stringResource(R.string.close))
        }
      }
      Text(
        stringResource(R.string.appearance_help),
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
      )
      Column(Modifier.selectableGroup(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        AppTheme.entries.forEach { theme ->
          AppChoiceRow(
            selected == theme,
            stringResource(themeLabel(theme)),
            if (theme == AppTheme.Dark) stringResource(R.string.theme_default) else null,
          ) {
            select(theme)
          }
        }
      }
    }
  }
}

// Debug mode: turning it on and off, where the latest log is, and sharing it or another one.
@Composable
internal fun DebugModeSheet(
  on: Boolean,
  // Where the latest log is; null while there is none.
  location: String?,
  dismiss: () -> Unit,
  select: (Boolean) -> Unit,
  // Shares the latest log.
  share: () -> Unit,
  // Opens the system's file browser where the logs are; null where it cannot show them.
  browse: (() -> Unit)?,
) {
  var choosing by rememberSaveable { mutableStateOf(false) }
  GlassSheet(dismiss) {
    Column(
      Modifier.fillMaxWidth()
        .verticalScroll(rememberScrollState())
        .padding(horizontal = 24.dp)
        .padding(bottom = 28.dp),
      verticalArrangement = Arrangement.spacedBy(18.dp),
    ) {
      Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
          stringResource(R.string.debug_mode),
          style = MaterialTheme.typography.headlineMedium,
          modifier = Modifier.weight(1f),
        )
        IconButton(onClick = dismiss, modifier = Modifier.glassMaterial(RoundedCornerShape(50))) {
          CastIcon(R.drawable.ic_close, stringResource(R.string.close))
        }
      }
      Text(
        stringResource(R.string.debug_mode_help),
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
      )
      Column(Modifier.selectableGroup(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        AppChoiceRow(!on, stringResource(R.string.debug_off), stringResource(R.string.theme_default)) {
          select(false)
        }
        AppChoiceRow(on, stringResource(R.string.debug_on), stringResource(R.string.debug_on_detail)) {
          select(true)
        }
      }
      Text(
        stringResource(R.string.debug_log_privacy),
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
      )
      if (location != null) {
        Text(stringResource(R.string.debug_log_file, location), style = MaterialTheme.typography.bodyMedium)
        Text(
          stringResource(R.string.debug_log_files),
          style = MaterialTheme.typography.bodySmall,
          color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        GlassButton(
          onClick = { if (browse != null) choosing = true else share() },
          prominent = true,
          modifier = Modifier.fillMaxWidth().testTag("debug-share"),
        ) {
          Text(stringResource(R.string.debug_share))
        }
      }
    }
  }
  if (choosing && location != null && browse != null)
    DebugShareDialog(
      latest = location.substringAfterLast('/'),
      dismiss = { choosing = false },
      share = {
        choosing = false
        share()
      },
      pick = {
        choosing = false
        browse()
      },
    )
}

// Which log to share: the latest, or one the user picks where Castor keeps them.
@Composable
private fun DebugShareDialog(latest: String, dismiss: () -> Unit, share: () -> Unit, pick: () -> Unit) {
  GlassDialog(dismiss) {
    Text(
      stringResource(R.string.debug_share_title),
      style = MaterialTheme.typography.headlineSmall,
      modifier = Modifier.semantics { heading() },
    )
    Text(
      stringResource(R.string.debug_share_question),
      style = MaterialTheme.typography.bodyMedium,
      color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    GlassButton(
      prominent = true,
      onClick = share,
      modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp).testTag("debug-share-latest"),
    ) {
      Text(stringResource(R.string.debug_share_latest))
    }
    Text(latest, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    GlassButton(onClick = pick, modifier = Modifier.fillMaxWidth().testTag("debug-share-pick")) {
      Text(stringResource(R.string.debug_share_pick))
    }
    GlassButton(onClick = dismiss, modifier = Modifier.fillMaxWidth()) {
      Text(stringResource(R.string.debug_share_cancel))
    }
  }
}

@Composable
private fun AppChoiceRow(chosen: Boolean, label: String, detail: String?, select: () -> Unit) {
  Row(
    Modifier.fillMaxWidth()
      .glassMaterial(MaterialTheme.shapes.medium, chosen)
      .selectable(chosen, role = Role.RadioButton, onClick = select)
      .heightIn(min = 76.dp)
      .padding(horizontal = 20.dp, vertical = 16.dp),
    verticalAlignment = Alignment.CenterVertically,
    horizontalArrangement = Arrangement.spacedBy(16.dp),
  ) {
    CompositionLocalProvider(
      LocalContentColor provides
        if (chosen) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface
    ) {
      Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text(label, style = MaterialTheme.typography.titleLarge)
        detail?.let {
          Text(
            it,
            style = MaterialTheme.typography.bodySmall,
            color =
              if (chosen) MaterialTheme.colorScheme.onPrimary
              else MaterialTheme.colorScheme.onSurfaceVariant,
          )
        }
      }
      if (chosen) CastIcon(R.drawable.ic_check)
    }
  }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TvPicker(
  state: MainScreenUiState,
  saved: SavedTv?,
  dismiss: () -> Unit,
  // Searches again; a host is also asked directly on every protocol.
  refresh: (String?) -> Unit,
  describe: (List<SavedTv>) -> Unit,
  select: (SavedTv) -> Unit,
  // The TV a cast is waiting for, which the last searches missed: the TV chosen here is cast to in its place.
  missing: String? = null,
  // Told whether the user is past the list, choosing how to reach a TV or typing its address.
  choosing: (Boolean) -> Unit = {},
  // The FCast receivers paired by their codes, and how a new pairing is kept.
  pairings: List<FCastPairing> = emptyList(),
  pair: (FCastPairing) -> Unit = {},
  forget: (FCastPairing) -> Unit = {},
  // The scanner for the TV at a host; tests put their own in its place.
  scanner: @Composable (
    host: String,
    paired: (FCastQr.Receiver) -> Unit,
    encrypted: (FCastQr.Receiver) -> Unit,
    cancel: () -> Unit,
  ) -> Unit = { host, paired, encrypted, cancel -> FCastScanner(host, paired, encrypted, cancel) },
) {
  var manual by rememberSaveable { mutableStateOf(false) }
  var selectedHost by rememberSaveable { mutableStateOf<String?>(null) }
  // The TV whose FCast code is being scanned. Kept beside the chosen TV so both come back after a rotation.
  var scanningHost by rememberSaveable { mutableStateOf<String?>(null) }
  var searchedFor by rememberSaveable { mutableStateOf<String?>(null) }
  var address by rememberSaveable { mutableStateOf("") }
  var type by rememberSaveable { mutableStateOf(DeviceType.DEVICE_TYPE_DLNA) }
  val televisions =
    if (state.discoveryComplete && !state.discovering) discoveredTvs(state.devices, saved)
    else emptyList()
  val selected = televisions.firstOrNull { it.host == selectedHost }
  LaunchedEffect(manual, selected == null) { choosing(manual || selected != null) }
  GlassSheet(dismiss) {
    Column(
      Modifier.fillMaxWidth()
        .verticalScroll(rememberScrollState())
        .imePadding()
        .padding(horizontal = 24.dp)
        .padding(bottom = 24.dp),
      verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
      Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        if (manual) {
          IconButton(onClick = { manual = false }) {
            CastIcon(R.drawable.ic_back, stringResource(R.string.back))
          }
        }
        Text(
          if (manual) stringResource(R.string.manual_title)
          else selected?.name ?: stringResource(R.string.choose_tv),
          style = MaterialTheme.typography.headlineMedium,
          modifier = Modifier.weight(1f),
        )
        IconButton(onClick = dismiss, modifier = Modifier.glassMaterial(RoundedCornerShape(50))) {
          CastIcon(R.drawable.ic_close, stringResource(R.string.close))
        }
      }
      when {
        manual -> {
          OutlinedTextField(
            address,
            { address = it },
            label = { Text(stringResource(R.string.tv_address)) },
            supportingText = { Text(stringResource(R.string.address_help)) },
            modifier = Modifier.fillMaxWidth().glassMaterial(MaterialTheme.shapes.medium),
            shape = MaterialTheme.shapes.medium,
            colors = glassFieldColors(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            singleLine = true,
          )
          val host = bareHost(address)
          GlassButton(
            onClick = {
              host?.let {
                searchedFor = it
                selectedHost = it
                manual = false
                refresh(it)
              }
            },
            enabled = host != null && state.ready,
            modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
          ) {
            CastIcon(R.drawable.ic_refresh)
            Spacer(Modifier.width(8.dp))
            Text(stringResource(R.string.find_address))
          }
          Text(
            stringResource(R.string.device_protocol),
            style = MaterialTheme.typography.titleMedium,
          )
          FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            receiverTypes.forEach { family ->
              GlassChoice(type == family, { type = family }, label = { Text(protocolName(family)) })
            }
          }
          GlassButton(
            prominent = true,
            onClick = { select(SavedTv(address.trim(), address.trim(), type, manual = true)) },
            enabled = address.isNotBlank(),
            modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
          ) {
            Text(stringResource(R.string.use_tv))
          }
        }
        selected != null -> {
          LaunchedEffect(selected.host) { describe(selected.protocols) }
          val scanning = scanningHost == selected.host
          val choice = fcastChoice(selected, pairings)
          val pairing = pairingFor(selected, pairings)
          val protocols =
            selected.protocols.filter { it.type != DeviceType.DEVICE_TYPE_FCAST } +
              listOfNotNull((choice as? FCastChoice.Ready)?.tv)
          val ranked = rankedProtocols(protocols, state.verdicts)
          val recommended = recommendedProtocol(ranked, state.verdicts)
          Text(
            stringResource(R.string.available_protocols),
            style = MaterialTheme.typography.titleMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
          )
          ranked.forEach { tv ->
            GlassPanel(
              Modifier.fillMaxWidth().testTag("receiver-protocol-${tv.type.number}"),
              // Every protocol keeps the TV's own name; the protocol and its address show beneath it.
              onClick = { select(tv.copy(name = selected.name)) },
            ) {
              ListItem(
                headlineContent = { Text(protocolName(tv.type)) },
                supportingContent = {
                  Column {
                    Text(receiverEndpoint(tv))
                    if (choice is FCastChoice.Ready && choice.paired && tv == choice.tv)
                      Text(stringResource(R.string.fcast_paired))
                    state.verdicts[verdictKey(tv)]?.let { Text(stringResource(verdictLabel(it))) }
                    if (tv == recommended)
                      Text(stringResource(R.string.recommended), color = MaterialTheme.colorScheme.primary)
                    if (state.occupying(tv) != null) Text(stringResource(R.string.tv_in_use))
                  }
                },
                leadingContent = { CastIcon(R.drawable.ic_cast) },
                trailingContent = { CastIcon(R.drawable.ic_next) },
                colors = ListItemDefaults.colors(containerColor = Color.Transparent),
              )
            }
          }
          if (choice is FCastChoice.Scan || choice is FCastChoice.Unsupported) {
            GlassPanel(
              Modifier.fillMaxWidth().testTag("receiver-protocol-${DeviceType.DEVICE_TYPE_FCAST_VALUE}"),
              onClick = { scanningHost = selected.host },
            ) {
              ListItem(
                headlineContent = { Text(protocolName(DeviceType.DEVICE_TYPE_FCAST)) },
                supportingContent = {
                  Text(
                    if (choice is FCastChoice.Unsupported)
                      stringResource(R.string.fcast_encrypted, choice.name)
                    else stringResource(R.string.fcast_scan_hint)
                  )
                },
                leadingContent = { CastIcon(R.drawable.ic_cast) },
                trailingContent = { CastIcon(R.drawable.ic_next) },
                colors = ListItemDefaults.colors(containerColor = Color.Transparent),
              )
            }
          }
          if (choice is FCastChoice.Unsupported && pairing != null &&
            selected.protocols.any { it.type == DeviceType.DEVICE_TYPE_FCAST }
          ) {
            var confirming by remember(selected.host, pairing) { mutableStateOf(false) }
            TextButton(onClick = { confirming = true }, modifier = Modifier.fillMaxWidth()) {
              Text(stringResource(R.string.fcast_use_discovery))
            }
            if (confirming) {
              AlertDialog(
                onDismissRequest = { confirming = false },
                title = { Text(stringResource(R.string.fcast_forget_title, selected.name)) },
                text = { Text(stringResource(R.string.fcast_forget_details)) },
                dismissButton = {
                  TextButton(onClick = { confirming = false }) { Text(stringResource(R.string.pair_cancel)) }
                },
                confirmButton = {
                  TextButton(onClick = {
                    confirming = false
                    forget(pairing)
                    val next = fcastChoice(selected, pairings - pairing)
                    if (next is FCastChoice.Ready) select(next.tv.copy(name = selected.name))
                  }) { Text(stringResource(R.string.fcast_forget_confirm)) }
                },
              )
            }
          }
          if (choice is FCastChoice.Ready && pairing != null)
            TextButton(
              onClick = { scanningHost = selected.host },
              modifier = Modifier.fillMaxWidth().testTag("fcast-rescan"),
            ) {
              Text(stringResource(R.string.fcast_rescan))
            }
          GlassButton(
            onClick = { selectedHost = null },
            modifier = Modifier.fillMaxWidth().testTag("receiver-back"),
          ) {
            CastIcon(R.drawable.ic_back)
            Spacer(Modifier.width(8.dp))
            Text(stringResource(R.string.back))
          }
          if (scanning)
            Dialog(
              onDismissRequest = { scanningHost = null },
              properties =
                DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
            ) {
              scanner(
                selected.host,
                { receiver ->
                  // The code is this TV's: keep it, then choose what FCast means for the TV now, which is its
                  // announced receiver when it has one and the paired one otherwise.
                  val made = paired(selected, receiver)
                  pair(made)
                  scanningHost = null
                  (fcastChoice(selected, withPairing(pairings, made)) as? FCastChoice.Ready)?.let {
                    select(it.tv.copy(name = selected.name))
                  }
                },
                { receiver ->
                  // Remembered so this TV is never cast to in the clear; the scanner stays open and says why.
                  pair(paired(selected, receiver))
                },
                { scanningHost = null },
              )
            }
        }
        else -> {
          if (missing != null) {
            Text(
              stringResource(R.string.missing_tv_title, missing),
              style = MaterialTheme.typography.titleMedium,
              modifier = Modifier.testTag("missing-tv").semantics { liveRegion = LiveRegionMode.Polite },
            )
            Text(
              stringResource(R.string.missing_tv_message),
              style = MaterialTheme.typography.bodyMedium,
              color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
          }
          // The picker looks for TVs for as long as it is open.
          if (state.ready) {
            LinearProgressIndicator(Modifier.fillMaxWidth())
            Text(stringResource(R.string.searching), style = MaterialTheme.typography.bodyMedium)
          }
          televisions.forEach { tv ->
            GlassPanel(
              Modifier.fillMaxWidth().testTag("receiver-tv-${tv.host}"),
              onClick = { selectedHost = tv.host },
            ) {
              ListItem(
                headlineContent = { Text(tv.name) },
                supportingContent = {
                  Column {
                    Text(tv.summary)
                    // A TV already showing a cast, whichever protocol it came by: pick another for a new one.
                    if (
                      state.sessions.any { session ->
                        receiverHost(session.cast.device.address)?.let { sameHost(it, tv.host) } == true
                      }
                    )
                      Text(stringResource(R.string.tv_in_use), color = MaterialTheme.colorScheme.primary)
                  }
                },
                leadingContent = { CastIcon(R.drawable.ic_tv) },
                trailingContent = { CastIcon(R.drawable.ic_next) },
                colors = ListItemDefaults.colors(containerColor = Color.Transparent),
              )
            }
          }
          if (!state.discovering && televisions.isEmpty()) {
            Text(stringResource(R.string.no_tvs), style = MaterialTheme.typography.titleMedium)
            Text(
              stringResource(R.string.no_tvs_help),
              style = MaterialTheme.typography.bodyMedium,
              color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
          }
          searchedFor
            ?.takeIf { host -> state.discoveryComplete && !state.discovering && televisions.none { it.host == host } }
            ?.let {
              Text(
                stringResource(R.string.address_not_found, it),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
              )
            }
          state.discoveryError?.let {
            Text(
              it,
              color = MaterialTheme.colorScheme.error,
              style = MaterialTheme.typography.bodyMedium,
            )
          }
          GlassButton(
            onClick = { refresh(null) },
            enabled = state.ready && !state.discovering,
            modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
          ) {
            CastIcon(R.drawable.ic_refresh)
            Spacer(Modifier.width(8.dp))
            Text(stringResource(R.string.search_again))
          }
          TextButton(onClick = { manual = true }, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.add_manually))
          }
        }
      }
    }
  }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun PlaybackSettings(
  initialHeight: String,
  initialSubtitles: String,
  initialPreferDirectDlna: Boolean,
  dismiss: () -> Unit,
  showDirectDlna: Boolean = true,
  saveOnlyChanges: Boolean = false,
  save: (String, String, Boolean) -> Unit,
) {
  var height by rememberSaveable { mutableStateOf(playbackQuality(initialHeight)) }
  var preferDirectDlna by rememberSaveable { mutableStateOf(initialPreferDirectDlna) }
  var subtitleMode by rememberSaveable {
    mutableStateOf(if (initialSubtitles in listOf("off", "auto")) initialSubtitles else "language")
  }
  var language by rememberSaveable {
    mutableStateOf(if (subtitleMode == "language") initialSubtitles else "")
  }
  val validLanguage =
    subtitleMode != "language" ||
      Regex("^[a-z]{2,3}$").matches(language.trim().lowercase(Locale.ROOT))
  val subtitles =
    if (subtitleMode == "language") language.trim().lowercase(Locale.ROOT) else subtitleMode
  val changed =
    height != playbackQuality(initialHeight) ||
      subtitles != initialSubtitles ||
      preferDirectDlna != initialPreferDirectDlna
  // Closing with unsaved changes asks first, whether through X, a tap outside, a swipe or Back.
  var confirmClose by rememberSaveable { mutableStateOf(false) }
  fun close() {
    if (changed) confirmClose = true else dismiss()
  }
  fun saveDraft() {
    if (changed || !saveOnlyChanges) save(height, subtitles, preferDirectDlna) else dismiss()
  }
  GlassSheet(
    dismiss,
    allowDismiss = {
      if (changed) confirmClose = true
      !changed
    },
  ) {
    if (confirmClose)
      UnsavedChangesDialog(
        canSave = validLanguage,
        keepEditing = { confirmClose = false },
        discard = dismiss,
        save = ::saveDraft,
      )
    Column(
      Modifier.fillMaxWidth()
        .verticalScroll(rememberScrollState())
        .imePadding()
        .padding(horizontal = 24.dp)
        .padding(bottom = 24.dp),
      verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
      Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
          stringResource(R.string.playback_settings),
          style = MaterialTheme.typography.headlineMedium,
          modifier = Modifier.weight(1f),
        )
        IconButton(onClick = ::close, modifier = Modifier.glassMaterial(RoundedCornerShape(50))) {
          CastIcon(R.drawable.ic_close, stringResource(R.string.close))
        }
      }
      Text(stringResource(R.string.quality), style = MaterialTheme.typography.titleMedium)
      FlowRow(
        modifier = Modifier.selectableGroup(),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
      ) {
        listOf(
            NATIVE_QUALITY to R.string.quality_native,
            OPTIMIZED_QUALITY to R.string.quality_optimized,
          )
          .forEach { (value, label) ->
            GlassChoice(
              height == value,
              { height = value },
              label = { Text(stringResource(label)) },
            )
          }
      }
      Text(
        stringResource(
          if (height == NATIVE_QUALITY) R.string.quality_native_help
          else R.string.quality_optimized_help
        ),
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
      )
      val native = height == NATIVE_QUALITY
      if (showDirectDlna) Row(
        modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)
          .toggleable(preferDirectDlna, enabled = native, role = Role.Switch) { preferDirectDlna = it },
        horizontalArrangement = Arrangement.spacedBy(16.dp),
        verticalAlignment = Alignment.CenterVertically,
      ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
          Text(stringResource(R.string.dlna_direct_download), style = MaterialTheme.typography.titleMedium)
          Text(
            stringResource(R.string.dlna_direct_download_help),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
          )
        }
        Switch(checked = preferDirectDlna, onCheckedChange = null, enabled = native)
      }
      HorizontalDivider()
      Text(stringResource(R.string.subtitles), style = MaterialTheme.typography.titleMedium)
      FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        listOf(
            "off" to R.string.subtitles_off,
            "auto" to R.string.subtitles_auto,
            "language" to R.string.subtitles_language,
          )
          .forEach { (value, label) ->
            GlassChoice(
              subtitleMode == value,
              { subtitleMode = value },
              label = { Text(stringResource(label)) },
            )
          }
      }
      if (subtitleMode == "language")
        OutlinedTextField(
          language,
          { language = it },
          label = { Text(stringResource(R.string.language_code)) },
          isError = !validLanguage,
          supportingText = { if (!validLanguage) Text(stringResource(R.string.language_invalid)) },
          singleLine = true,
          modifier = Modifier.fillMaxWidth().glassMaterial(MaterialTheme.shapes.medium),
          shape = MaterialTheme.shapes.medium,
          colors = glassFieldColors(),
        )
      if (subtitleMode != "off")
        Text(
          stringResource(
            if (height == NATIVE_QUALITY) R.string.subtitles_native_help
            else R.string.subtitles_help
          ),
          style = MaterialTheme.typography.bodyMedium,
          color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
      GlassButton(
        prominent = true,
        onClick = ::saveDraft,
        enabled = validLanguage,
        modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp),
      ) {
        Text(stringResource(R.string.save))
      }
    }
  }
}

// Shown while a cast waits for its TV to answer; it closes by itself once the TV is found.
@Composable
internal fun WaitingForTv(tv: String, cancel: () -> Unit) {
  GlassDialog(cancel) {
    Text(
      stringResource(R.string.waiting_tv_title, tv),
      style = MaterialTheme.typography.headlineSmall,
      modifier = Modifier.testTag("waiting-tv").semantics { heading() },
    )
    LinearProgressIndicator(Modifier.fillMaxWidth())
    Text(
      stringResource(R.string.waiting_tv_message),
      style = MaterialTheme.typography.bodyMedium,
      color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    GlassButton(onClick = cancel, modifier = Modifier.fillMaxWidth().testTag("waiting-tv-cancel")) {
      Text(stringResource(R.string.pair_cancel))
    }
  }
}

@Composable
internal fun PairingDialog(
  pairing: PairingUiState,
  retry: () -> Unit,
  finish: (String) -> Unit,
  cancel: () -> Unit,
) {
  var pin by rememberSaveable(pairing.pairingId) { mutableStateOf("") }
  GlassDialog(cancel) {
    Text(
      stringResource(R.string.pair_title),
      style = MaterialTheme.typography.headlineSmall,
      modifier = Modifier.semantics { heading() },
    )
    Text(
      stringResource(R.string.pair_message, pairing.tv),
      style = MaterialTheme.typography.bodyMedium,
      color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    when {
      pairing.pairingId != null ->
        OutlinedTextField(
          pin,
          { value -> pin = value.filter(Char::isDigit).take(8) },
          // A placeholder, not a label: a floating label moves the outline below the glass surface.
          placeholder = { Text(stringResource(R.string.pair_pin)) },
          modifier = Modifier.fillMaxWidth().glassMaterial(MaterialTheme.shapes.medium).testTag("pairing-pin"),
          shape = MaterialTheme.shapes.medium,
          colors = glassFieldColors(),
          keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
          singleLine = true,
          enabled = !pairing.busy,
        )
      pairing.busy -> {
        LinearProgressIndicator(Modifier.fillMaxWidth())
        Text(stringResource(R.string.pair_asking), style = MaterialTheme.typography.bodyMedium)
      }
    }
    if (pairing.wrongPin)
      Text(stringResource(R.string.pair_wrong_pin), color = MaterialTheme.colorScheme.error)
    pairing.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
    if (pairing.pairingId != null)
      GlassButton(
        prominent = true,
        onClick = { finish(pin) },
        enabled = pin.isNotBlank() && !pairing.busy,
        modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp).testTag("pairing-confirm"),
      ) {
        Text(stringResource(R.string.pair_confirm))
      }
    else if (!pairing.busy)
      GlassButton(onClick = retry, modifier = Modifier.fillMaxWidth().testTag("pairing-retry")) {
        Text(stringResource(R.string.pair_retry))
      }
    GlassButton(onClick = cancel, modifier = Modifier.fillMaxWidth().testTag("pairing-cancel")) {
      Text(stringResource(R.string.pair_cancel))
    }
  }
}

@Composable
private fun UnsavedChangesDialog(
  canSave: Boolean,
  keepEditing: () -> Unit,
  discard: () -> Unit,
  save: () -> Unit,
) {
  GlassDialog(keepEditing) {
    Text(
      stringResource(R.string.unsaved_title),
      style = MaterialTheme.typography.headlineSmall,
      modifier = Modifier.semantics { heading() },
    )
    Text(
      stringResource(if (canSave) R.string.unsaved_message else R.string.unsaved_invalid),
      style = MaterialTheme.typography.bodyMedium,
      color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    GlassButton(
      prominent = true,
      onClick = save,
      enabled = canSave,
      modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp).testTag("unsaved-save"),
    ) {
      Text(stringResource(R.string.save))
    }
    GlassButton(onClick = discard, modifier = Modifier.fillMaxWidth()) {
      Text(stringResource(R.string.dont_save))
    }
  }
}
