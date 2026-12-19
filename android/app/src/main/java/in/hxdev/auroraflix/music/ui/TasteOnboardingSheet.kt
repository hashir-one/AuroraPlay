package `in`.hxdev.auroraflix.music.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import `in`.hxdev.auroraflix.music.MusicUiState
import `in`.hxdev.auroraflix.music.model.OnboardingArtistOptionDto
import `in`.hxdev.auroraflix.ui.components.AuroraPosterImage
import `in`.hxdev.auroraflix.ui.theme.GoldBorder
import `in`.hxdev.auroraflix.ui.theme.GoldBright
import `in`.hxdev.auroraflix.ui.theme.GoldInk
import `in`.hxdev.auroraflix.ui.theme.GoldPrimary
import `in`.hxdev.auroraflix.ui.theme.ObsidianBg
import `in`.hxdev.auroraflix.ui.theme.ObsidianCard
import `in`.hxdev.auroraflix.ui.theme.TextPrimary
import `in`.hxdev.auroraflix.ui.theme.TextSecondary
import kotlinx.coroutines.delay

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun TasteOnboardingSheet(
    uiState: MusicUiState,
    onRefreshCatalog: (languages: List<String>, query: String, seedIds: List<String>) -> Unit,
    onSubmit: (languages: List<String>, artists: List<OnboardingArtistOptionDto>, skipped: Boolean) -> Unit,
    onDismiss: () -> Unit,
) {
    AnimatedVisibility(
        visible = uiState.onboardingOpen,
        enter = fadeIn(),
        exit = fadeOut(),
    ) {
        BackHandler(enabled = uiState.onboardingOpen) {
            onDismiss()
        }

        var step by remember { mutableIntStateOf(0) }
        val chosenLangs = remember { mutableStateListOf<String>() }
        val chosenArtists = remember { mutableStateListOf<OnboardingArtistOptionDto>() }
        var searchQuery by remember { mutableStateOf("") }

        LaunchedEffect(uiState.onboardingOpen) {
            if (uiState.onboardingOpen) {
                chosenLangs.clear()
                chosenLangs.addAll(uiState.onboardingSavedLanguages)
                chosenArtists.clear()
                chosenArtists.addAll(uiState.onboardingSavedArtists)
                step = 0
            }
        }

        LaunchedEffect(step, searchQuery, chosenLangs.toList(), chosenArtists.map { it.id }) {
            if (!uiState.onboardingOpen || step != 1) return@LaunchedEffect
            delay(260L)
            onRefreshCatalog(chosenLangs.toList(), searchQuery.trim(), chosenArtists.map { it.id })
        }

        Column(
            modifier = Modifier
                .fillMaxSize()
                .background(ObsidianBg.copy(alpha = 0.98f))
                .statusBarsPadding()
                .navigationBarsPadding()
                .padding(horizontal = 18.dp, vertical = 12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Icon(Icons.Rounded.AutoAwesome, contentDescription = null, tint = GoldBright, modifier = Modifier.size(20.dp))
                    Text(
                        text = if (step == 0) "Step 1 of 2 • Choose Languages" else "Step 2 of 2 • Pick Favorite Artists",
                        color = GoldBright,
                        fontSize = 13.sp,
                        fontWeight = FontWeight.Bold,
                    )
                }
                IconButton(onClick = onDismiss) {
                    Icon(Icons.Rounded.Close, contentDescription = "Close", tint = TextSecondary)
                }
            }

            Spacer(Modifier.height(6.dp))
            Text(
                text = if (step == 0) "What do you love listening to?" else "Pick artists to tune your Taste Radio",
                color = TextPrimary,
                fontSize = 22.sp,
                fontWeight = FontWeight.ExtraBold,
            )
            Text(
                text = if (step == 0) {
                    "Pick languages you enjoy so your Home Mixes & Radio prioritize your vibe."
                } else {
                    "Tap artists below — similar artists will expand automatically based on your picks."
                },
                color = TextSecondary,
                fontSize = 13.sp,
                modifier = Modifier.padding(top = 4.dp, bottom = 14.dp),
            )

            if (step == 0) {
                FlowRow(
                    modifier = Modifier.weight(1f).fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    uiState.onboardingLanguages.forEach { lang ->
                        val active = chosenLangs.contains(lang)
                        Row(
                            modifier = Modifier
                                .clip(RoundedCornerShape(22.dp))
                                .background(if (active) GoldPrimary else ObsidianCard)
                                .border(1.dp, if (active) GoldBright else GoldBorder, RoundedCornerShape(22.dp))
                                .clickable {
                                    if (active) chosenLangs.remove(lang) else chosenLangs.add(lang)
                                }
                                .padding(horizontal = 16.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            if (active) {
                                Icon(Icons.Rounded.Check, null, tint = GoldInk, modifier = Modifier.size(16.dp))
                            }
                            Text(
                                text = lang,
                                color = if (active) GoldInk else TextPrimary,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }
            } else {
                OutlinedTextField(
                    value = searchQuery,
                    onValueChange = { searchQuery = it },
                    placeholder = { Text("Search artists...", fontSize = 13.sp) },
                    leadingIcon = { Icon(Icons.Rounded.Search, null, tint = TextSecondary) },
                    singleLine = true,
                    shape = RoundedCornerShape(24.dp),
                    colors = OutlinedTextFieldDefaults.colors(
                        focusedBorderColor = GoldBright,
                        unfocusedBorderColor = GoldBorder,
                        focusedTextColor = TextPrimary,
                        unfocusedTextColor = TextPrimary,
                    ),
                    modifier = Modifier.fillMaxWidth().padding(bottom = 12.dp),
                )

                Box(modifier = Modifier.weight(1f).fillMaxWidth()) {
                    if (uiState.onboardingLoading && uiState.onboardingCatalogArtists.isEmpty()) {
                        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                            CircularProgressIndicator(color = GoldBright)
                        }
                    } else {
                        LazyVerticalGrid(
                            columns = GridCells.Adaptive(minSize = 104.dp),
                            contentPadding = PaddingValues(bottom = 12.dp),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            items(uiState.onboardingCatalogArtists, key = { it.id }) { artist ->
                                val selected = chosenArtists.any { it.id == artist.id }
                                Column(
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(14.dp))
                                        .background(if (selected) GoldPrimary.copy(alpha = 0.16f) else ObsidianCard)
                                        .border(
                                            width = if (selected) 1.5.dp else 1.dp,
                                            color = if (selected) GoldBright else Color.White.copy(alpha = 0.10f),
                                            shape = RoundedCornerShape(14.dp),
                                        )
                                        .clickable {
                                            if (selected) chosenArtists.removeAll { it.id == artist.id }
                                            else chosenArtists.add(artist)
                                        }
                                        .padding(10.dp),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                ) {
                                    Box(modifier = Modifier.size(64.dp), contentAlignment = Alignment.BottomEnd) {
                                        Box(modifier = Modifier.fillMaxSize().clip(CircleShape)) {
                                            AuroraPosterImage(
                                                primaryUrl = artist.imageUrl,
                                                fallbackUrl = artist.imageUrl,
                                                title = artist.name,
                                                modifier = Modifier.fillMaxSize(),
                                            )
                                        }
                                        if (selected) {
                                            Box(
                                                modifier = Modifier
                                                    .size(22.dp)
                                                    .clip(CircleShape)
                                                    .background(GoldPrimary),
                                                contentAlignment = Alignment.Center,
                                            ) {
                                                Icon(Icons.Rounded.Check, null, tint = GoldInk, modifier = Modifier.size(14.dp))
                                            }
                                        }
                                    }
                                    Spacer(Modifier.height(6.dp))
                                    Text(
                                        text = artist.name,
                                        color = if (selected) GoldBright else TextPrimary,
                                        fontSize = 12.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    if (artist.reason.isNotBlank()) {
                                        Text(
                                            text = artist.reason,
                                            color = GoldBright.copy(alpha = 0.85f),
                                            fontSize = 10.sp,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TextButton(onClick = { onSubmit(chosenLangs.toList(), chosenArtists.toList(), true) }) {
                    Text("Skip for now", color = TextSecondary)
                }

                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (step == 1) {
                        OutlinedButton(onClick = { step = 0 }) {
                            Text("Back", color = TextPrimary)
                        }
                    }
                    Button(
                        onClick = {
                            if (step == 0) {
                                step = 1
                            } else {
                                onSubmit(chosenLangs.toList(), chosenArtists.toList(), false)
                            }
                        },
                        colors = ButtonDefaults.buttonColors(containerColor = GoldPrimary, contentColor = GoldInk),
                    ) {
                        Text(
                            text = if (step == 0) "Next (${chosenLangs.size})" else "Finish Tuning (${chosenArtists.size})",
                            fontWeight = FontWeight.Bold,
                        )
                    }
                }
            }
        }
    }
}
