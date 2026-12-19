package `in`.hxdev.auroraflix.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.LinearOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.LiveTv
import androidx.compose.material.icons.rounded.Movie
import androidx.compose.material.icons.rounded.MusicNote
import androidx.compose.material.icons.rounded.VideoLibrary
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import `in`.hxdev.auroraflix.R
import `in`.hxdev.auroraflix.ui.theme.AuroraCyan
import `in`.hxdev.auroraflix.ui.theme.GoldBright
import `in`.hxdev.auroraflix.ui.theme.GoldPrimary
import `in`.hxdev.auroraflix.ui.theme.StatusEmerald
import `in`.hxdev.auroraflix.ui.theme.TextPrimary
import `in`.hxdev.auroraflix.ui.theme.TextSecondary
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private data class SplashEcosystemPillar(
    val label: String,
    val icon: ImageVector,
    val accent: Color,
)

/**
 * Full-screen Stage 2 Aurora All-In-One Splash Loader showcasing the Desktop
 * 3D Obsidian Prism icon inside counter-rotating Northern-Lights orbital rings,
 * paired with a sequential Movies · Series · Live TV · Music showcase strip.
 */
@Composable
fun AuroraSplashOverlay(
    visible: Boolean,
    modifier: Modifier = Modifier,
) {
    AnimatedVisibility(
        visible = visible,
        modifier = modifier.fillMaxSize(),
        enter = EnterTransition.None,
        exit = fadeOut(animationSpec = tween(durationMillis = 440, easing = FastOutSlowInEasing)) +
            scaleOut(targetScale = 1.05f, animationSpec = tween(durationMillis = 440, easing = FastOutSlowInEasing)),
    ) {
        val emblemScale = remember { Animatable(0.76f) }
        val emblemAlpha = remember { Animatable(0.65f) }
        val orbitalAlpha = remember { Animatable(0f) }
        val sheenOffset = remember { Animatable(-0.55f) }
        val wordAlpha = remember { Animatable(0f) }
        val wordSlideDp = remember { Animatable(14f) }
        val wordSpacingSp = remember { Animatable(4.8f) }
        val pillarRowAlpha = remember { Animatable(0f) }
        val barProgress = remember { Animatable(0f) }

        val infinite = rememberInfiniteTransition(label = "splash_aurora")
        val ambientPulse by infinite.animateFloat(
            initialValue = 0.88f,
            targetValue = 1.12f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 2400, easing = FastOutSlowInEasing),
                repeatMode = RepeatMode.Reverse,
            ),
            label = "aura_pulse",
        )
        val orbitalSpin by infinite.animateFloat(
            initialValue = 0f,
            targetValue = 360f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 7200, easing = LinearEasing),
                repeatMode = RepeatMode.Restart,
            ),
            label = "orbital_spin",
        )
        val counterSpin by infinite.animateFloat(
            initialValue = 360f,
            targetValue = 0f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 9800, easing = LinearEasing),
                repeatMode = RepeatMode.Restart,
            ),
            label = "counter_spin",
        )
        val barShimmer by infinite.animateFloat(
            initialValue = -0.35f,
            targetValue = 1.35f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 1250, easing = LinearEasing),
                repeatMode = RepeatMode.Restart,
            ),
            label = "bar_shimmer",
        )

        LaunchedEffect(Unit) {
            launch {
                emblemAlpha.animateTo(1f, tween(360, easing = LinearOutSlowInEasing))
            }
            launch {
                emblemScale.animateTo(
                    1f,
                    spring(
                        dampingRatio = 0.66f,
                        stiffness = Spring.StiffnessLow,
                    ),
                )
            }
            launch {
                delay(120L)
                orbitalAlpha.animateTo(1f, tween(580, easing = FastOutSlowInEasing))
            }
            launch {
                delay(280L)
                sheenOffset.animateTo(1.55f, tween(1100, easing = FastOutSlowInEasing))
            }
            launch {
                delay(240L)
                wordAlpha.animateTo(1f, tween(520, easing = FastOutSlowInEasing))
            }
            launch {
                delay(240L)
                wordSlideDp.animateTo(0f, tween(560, easing = FastOutSlowInEasing))
            }
            launch {
                delay(240L)
                wordSpacingSp.animateTo(0.6f, tween(800, easing = FastOutSlowInEasing))
            }
            launch {
                delay(420L)
                pillarRowAlpha.animateTo(1f, tween(480, easing = FastOutSlowInEasing))
            }
            launch {
                delay(320L)
                barProgress.animateTo(1f, tween(2200, easing = FastOutSlowInEasing))
            }
        }

        val pillars = remember {
            listOf(
                SplashEcosystemPillar("Movies", Icons.Rounded.Movie, Color(0xFFF6DF8A)),
                SplashEcosystemPillar("Series", Icons.Rounded.VideoLibrary, Color(0xFFD4AF37)),
                SplashEcosystemPillar("Live TV", Icons.Rounded.LiveTv, Color(0xFF38BDF8)),
                SplashEcosystemPillar("Music", Icons.Rounded.MusicNote, Color(0xFF34D399)),
            )
        }

        val prog = barProgress.value.coerceIn(0f, 1f)
        val activePillarIdx = when {
            prog < 0.25f -> 0
            prog < 0.50f -> 1
            prog < 0.75f -> 2
            prog < 0.96f -> 3
            else -> -1
        }
        val statusText = when {
            prog < 0.28f -> "Initializing Movies & Cinema..."
            prog < 0.54f -> "Syncing Series & Watchlist..."
            prog < 0.80f -> "Connecting Live TV Streams..."
            prog < 0.96f -> "Tuning Hi-Res Music Studio..."
            else -> "All-In-One Studio Ready"
        }

        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(Color(0xFF040509))
                .pointerInput(Unit) {
                    awaitPointerEventScope {
                        while (true) {
                            awaitPointerEvent()
                        }
                    }
                },
            contentAlignment = Alignment.Center,
        ) {
            val goldPrimary = GoldPrimary
            val goldBright = GoldBright

            // Northern-Lights Aurora Curtain + Radial Obsidian Glow Backdrop
            Canvas(modifier = Modifier.fillMaxSize()) {
                val center = Offset(size.width * 0.5f, size.height * 0.39f)
                val glowRadius = size.minDimension * 0.74f * ambientPulse
                drawCircle(
                    brush = Brush.radialGradient(
                        0.0f to AuroraCyan.copy(alpha = 0.16f),
                        0.36f to StatusEmerald.copy(alpha = 0.12f),
                        0.68f to goldPrimary.copy(alpha = 0.10f),
                        1.0f to Color.Transparent,
                        center = center,
                        radius = glowRadius,
                    ),
                    radius = glowRadius,
                    center = center,
                )

                val curtain1 = Path().apply {
                    moveTo(-size.width * 0.08f, size.height * 0.36f)
                    cubicTo(
                        size.width * 0.28f,
                        size.height * 0.25f,
                        size.width * 0.56f,
                        size.height * 0.42f,
                        size.width * 1.08f,
                        size.height * 0.30f,
                    )
                }
                drawPath(
                    path = curtain1,
                    brush = Brush.horizontalGradient(
                        listOf(Color.Transparent, AuroraCyan.copy(alpha = 0.14f), StatusEmerald.copy(alpha = 0.15f), Color.Transparent),
                    ),
                    style = Stroke(width = 36.dp.toPx(), cap = StrokeCap.Round),
                )

                val curtain2 = Path().apply {
                    moveTo(-size.width * 0.06f, size.height * 0.44f)
                    cubicTo(
                        size.width * 0.34f,
                        size.height * 0.34f,
                        size.width * 0.64f,
                        size.height * 0.49f,
                        size.width * 1.06f,
                        size.height * 0.38f,
                    )
                }
                drawPath(
                    path = curtain2,
                    brush = Brush.horizontalGradient(
                        listOf(Color.Transparent, goldPrimary.copy(alpha = 0.14f), goldBright.copy(alpha = 0.16f), Color.Transparent),
                    ),
                    style = Stroke(width = 22.dp.toPx(), cap = StrokeCap.Round),
                )
            }

            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 24.dp),
            ) {
                Box(
                    contentAlignment = Alignment.Center,
                    modifier = Modifier.size(182.dp),
                ) {
                    // Counter-rotating dashed hairline inner orbit + Cyan->Emerald->Gold outer sweep ring
                    Canvas(
                        modifier = Modifier
                            .fillMaxSize()
                            .alpha(orbitalAlpha.value),
                    ) {
                        val outerPad = size.width * 0.04f
                        val outerRect = Size(size.width - outerPad * 2f, size.height - outerPad * 2f)
                        rotate(degrees = orbitalSpin) {
                            drawArc(
                                brush = Brush.sweepGradient(
                                    0.0f to Color.Transparent,
                                    0.32f to AuroraCyan.copy(alpha = 0.72f),
                                    0.58f to StatusEmerald.copy(alpha = 0.76f),
                                    0.84f to goldBright.copy(alpha = 0.85f),
                                    1.0f to Color.Transparent,
                                ),
                                startAngle = 0f,
                                sweepAngle = 245f,
                                useCenter = false,
                                topLeft = Offset(outerPad, outerPad),
                                size = outerRect,
                                style = Stroke(width = 2.dp.toPx(), cap = StrokeCap.Round),
                            )
                        }

                        val innerPad = size.width * 0.11f
                        val innerRect = Size(size.width - innerPad * 2f, size.height - innerPad * 2f)
                        rotate(degrees = counterSpin) {
                            drawArc(
                                color = Color.White.copy(alpha = 0.14f),
                                startAngle = 0f,
                                sweepAngle = 360f,
                                useCenter = false,
                                topLeft = Offset(innerPad, innerPad),
                                size = innerRect,
                                style = Stroke(
                                    width = 1.dp.toPx(),
                                    pathEffect = PathEffect.dashPathEffect(floatArrayOf(10f, 14f), 0f),
                                ),
                            )
                        }
                    }

                    // Desktop Obsidian Prism Icon inside Frosted Gold-Rimmed Plinth + Sheen Sweep
                    val plinthShape = RoundedCornerShape(30.dp)
                    Box(
                        modifier = Modifier
                            .size(120.dp)
                            .graphicsLayer {
                                scaleX = emblemScale.value
                                scaleY = emblemScale.value
                                alpha = emblemAlpha.value
                            }
                            .shadow(22.dp, plinthShape, ambientColor = GoldPrimary.copy(alpha = 0.32f), spotColor = AuroraCyan.copy(alpha = 0.25f))
                            .auroraPureGlass(shape = plinthShape, strong = true, accentRim = true),
                        contentAlignment = Alignment.Center,
                    ) {
                        Image(
                            painter = painterResource(id = R.drawable.ic_auroraplay_prism),
                            contentDescription = "AuroraPlay",
                            contentScale = ContentScale.Crop,
                            modifier = Modifier
                                .size(98.dp)
                                .clip(RoundedCornerShape(22.dp)),
                        )
                        Canvas(modifier = Modifier.size(98.dp).clip(RoundedCornerShape(22.dp))) {
                            if (sheenOffset.value in -0.55f..1.55f) {
                                val bandStart = size.width * sheenOffset.value
                                val bandWidth = size.width * 0.36f
                                drawRect(
                                    brush = Brush.linearGradient(
                                        0.0f to Color.Transparent,
                                        0.5f to Color(0x42FFFFFF),
                                        1.0f to Color.Transparent,
                                        start = Offset(bandStart, 0f),
                                        end = Offset(bandStart + bandWidth, size.height * 0.85f),
                                    ),
                                )
                            }
                        }
                    }
                }

                Spacer(modifier = Modifier.height(14.dp))

                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    modifier = Modifier
                        .alpha(wordAlpha.value)
                        .offset {
                            IntOffset(
                                x = 0,
                                y = wordSlideDp.value.dp.toPx().roundToInt(),
                            )
                        },
                ) {
                    AuroraPlayWordmark(
                        fontSize = 27.sp,
                        letterSpacing = wordSpacingSp.value.sp,
                    )
                    Spacer(modifier = Modifier.height(7.dp))
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Box(
                            modifier = Modifier
                                .width(22.dp)
                                .height(1.dp)
                                .background(
                                    Brush.horizontalGradient(
                                        listOf(Color.Transparent, AuroraCyan.copy(alpha = 0.72f)),
                                    ),
                                ),
                        )
                        Text(
                            text = "ALL-IN-ONE STREAMING STUDIO",
                            fontSize = 10.sp,
                            fontWeight = FontWeight.Bold,
                            letterSpacing = 2.6.sp,
                            color = GoldBright.copy(alpha = 0.88f),
                            maxLines = 1,
                        )
                        Box(
                            modifier = Modifier
                                .width(22.dp)
                                .height(1.dp)
                                .background(
                                    Brush.horizontalGradient(
                                        listOf(GoldBright.copy(alpha = 0.72f), Color.Transparent),
                                    ),
                                ),
                        )
                    }
                }

                Spacer(modifier = Modifier.height(20.dp))

                // Sequential All-in-One Pillars Strip: Movies | Series | Live TV | Music
                Row(
                    modifier = Modifier
                        .widthIn(max = 360.dp)
                        .fillMaxWidth()
                        .alpha(pillarRowAlpha.value),
                    horizontalArrangement = Arrangement.spacedBy(7.dp),
                ) {
                    pillars.forEachIndexed { idx, pillar ->
                        val lit = prog > (idx * 0.22f) || prog >= 0.96f
                        val isCurrent = activePillarIdx == idx
                        val liftScale by animateFloatAsState(
                            targetValue = if (isCurrent) 1.05f else 1f,
                            animationSpec = tween(durationMillis = 220, easing = FastOutSlowInEasing),
                            label = "pillar_scale_$idx",
                        )
                        val shape = RoundedCornerShape(14.dp)

                        Column(
                            modifier = Modifier
                                .weight(1f)
                                .graphicsLayer {
                                    scaleX = liftScale
                                    scaleY = liftScale
                                }
                                .clip(shape)
                                .background(
                                    when {
                                        isCurrent -> pillar.accent.copy(alpha = 0.16f)
                                        lit -> Color.White.copy(alpha = 0.06f)
                                        else -> Color.White.copy(alpha = 0.025f)
                                    },
                                )
                                .border(
                                    width = 1.dp,
                                    color = when {
                                        isCurrent -> pillar.accent.copy(alpha = 0.75f)
                                        lit -> Color.White.copy(alpha = 0.18f)
                                        else -> Color.White.copy(alpha = 0.07f)
                                    },
                                    shape = shape,
                                )
                                .padding(horizontal = 4.dp, vertical = 9.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(5.dp),
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(28.dp)
                                    .clip(CircleShape)
                                    .background(pillar.accent.copy(alpha = if (lit) 0.16f else 0.06f)),
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    imageVector = pillar.icon,
                                    contentDescription = pillar.label,
                                    tint = if (lit) pillar.accent else TextSecondary.copy(alpha = 0.45f),
                                    modifier = Modifier.size(16.dp),
                                )
                            }
                            Text(
                                text = pillar.label,
                                color = if (lit) TextPrimary else TextSecondary.copy(alpha = 0.50f),
                                fontSize = 10.5.sp,
                                fontWeight = FontWeight.Bold,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }

                Spacer(modifier = Modifier.height(22.dp))

                // Sleek Cyan-Emerald-Gold Shimmering Loader Filament + Dynamic Caption
                Box(
                    modifier = Modifier
                        .width(176.dp)
                        .height(4.dp)
                        .alpha(wordAlpha.value)
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color.White.copy(alpha = 0.14f)),
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth(prog)
                            .height(4.dp)
                            .clip(RoundedCornerShape(999.dp))
                            .background(
                                Brush.horizontalGradient(
                                    colors = listOf(
                                        AuroraCyan,
                                        StatusEmerald,
                                        GoldBright,
                                        GoldPrimary,
                                    ),
                                    startX = barShimmer * 320f,
                                    endX = barShimmer * 320f + 220f,
                                ),
                            ),
                    )
                }

                Spacer(modifier = Modifier.height(9.dp))

                Text(
                    text = statusText,
                    color = TextSecondary.copy(alpha = 0.85f),
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    modifier = Modifier.alpha(pillarRowAlpha.value),
                )
            }
        }
    }
}
