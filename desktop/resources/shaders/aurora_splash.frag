#version 440

layout(location = 0) in vec2 qt_TexCoord0;
layout(location = 0) out vec4 fragColor;

layout(std140, binding = 0) uniform buf {
    mat4 qt_Matrix;
    float qt_Opacity;
    vec2 uResolution;
    float uTime;
    float uForm;
    float uRotY;
    float uRotX;
    float uFlash;
    float uUnit;
    float uLight;
    vec4 uAccent;
};

vec3 sky(vec2 q, float t, float lightMode, vec3 accent) {
    vec3 c = lightMode > 0.5
        ? mix(vec3(0.985, 0.968, 0.930), vec3(1.000, 0.996, 0.988), smoothstep(-1.0, 1.0, q.y))
        : mix(vec3(0.014, 0.018, 0.032), vec3(0.032, 0.038, 0.062), smoothstep(-1.0, 1.0, q.y));

    float fadeIn = smoothstep(0.0, 1.05, t);
    for (int i = 0; i < 3; i++) {
        float fi = float(i);
        float w = q.y - 0.24 - 0.16 * fi
                + 0.20 * sin(q.x * (1.55 + fi * 0.48) + t * (0.58 + fi * 0.20) + fi * 2.15)
                + 0.08 * sin(q.x * 4.1 - t * 0.78 + fi * 1.1);
        float band = exp(-w * w * 21.0) + 0.52 * exp(-max(w, 0.0) * 3.1) * smoothstep(-0.12, 0.05, w);
        float rays = 0.65 + 0.35 * sin(q.x * 21.0 + sin(q.x * 6.5 + t) * 2.8 + fi * 4.7);
        float a = band * rays * fadeIn;

        vec3 curtainCol;
        if (lightMode > 0.5) {
            curtainCol = (i == 0) ? vec3(0.28, 0.72, 0.88)
                       : (i == 1) ? vec3(0.24, 0.76, 0.58)
                                  : mix(vec3(0.86, 0.67, 0.26), accent, 0.35);
            c = mix(c, curtainCol, clamp(a * 0.26, 0.0, 1.0));
        } else {
            curtainCol = (i == 0) ? vec3(0.18, 0.74, 0.96)
                       : (i == 1) ? vec3(0.16, 0.82, 0.58)
                                  : mix(vec3(0.95, 0.82, 0.42), accent, 0.35);
            c += curtainCol * a * 0.29;
        }
    }

    vec2 g = floor(q * 86.0);
    float h = fract(sin(dot(g, vec2(12.9898, 78.233))) * 43758.5453);
    float star = step(0.9935, h) * (0.5 + 0.5 * sin(t * 2.9 + h * 85.0))
               * smoothstep(0.5, 0.0, length(fract(q * 86.0) - 0.5)) * fadeIn;
    return lightMode > 0.5
        ? mix(c, vec3(0.76, 0.56, 0.16), star * 0.42)
        : c + vec3(0.98, 0.89, 0.62) * star * 0.52;
}

float sdTriangle(vec2 p, float r) {
    const float k = 1.7320508;
    p.x = abs(p.x) - r;
    p.y = p.y + r / k;
    if (p.x + k * p.y > 0.0) {
        p = vec2(p.x - k * p.y, -k * p.x - p.y) * 0.5;
    }
    p.x -= clamp(p.x, -2.0 * r, 0.0);
    return -length(p) * sign(p.y);
}

float mapPrism(vec3 p, mat3 rotM, float formScale) {
    p = rotM * p;
    float d = sdTriangle(vec2(-p.y, p.x), 0.46 * formScale) - 0.13 * formScale;
    vec2 w = vec2(d, abs(p.z) - 0.072 * formScale);
    return min(max(w.x, w.y), 0.0) + length(max(w, 0.0)) - 0.088 * formScale;
}

vec3 calcNormal(vec3 p, mat3 rotM, float formScale) {
    vec2 e = vec2(0.0025, 0.0);
    return normalize(vec3(
        mapPrism(p + e.xyy, rotM, formScale) - mapPrism(p - e.xyy, rotM, formScale),
        mapPrism(p + e.yxy, rotM, formScale) - mapPrism(p - e.yxy, rotM, formScale),
        mapPrism(p + e.yyx, rotM, formScale) - mapPrism(p - e.yyx, rotM, formScale)
    ));
}

void main() {
    vec2 res = max(uResolution, vec2(1.0));
    vec2 frag = vec2(qt_TexCoord0.x, 1.0 - qt_TexCoord0.y) * res;
    float minR = min(res.x, res.y);
    vec2 q = (2.0 * frag - res) / minR;
    vec2 cen = vec2(0.0, (res.y * 0.18) / minR);

    vec3 accent = uAccent.rgb;
    vec3 col = sky(q, uTime, uLight, accent);

    vec2 s = (q - cen) / max(uUnit, 0.05);
    float halo = exp(-dot(s, s) * 2.7) * uForm;
    if (uLight > 0.5) {
        col = mix(col, mix(vec3(0.95, 0.80, 0.42), accent, 0.25), halo * 0.26);
    } else {
        col += mix(vec3(0.22, 0.68, 0.90), vec3(0.92, 0.72, 0.26), 0.45) * halo * 0.30;
    }

    float cy = cos(uRotY), sy = sin(uRotY);
    float cx = cos(uRotX), sx = sin(uRotX);
    mat3 rotM = mat3(cy, 0.0, sy, 0.0, 1.0, 0.0, -sy, 0.0, cy)
              * mat3(1.0, 0.0, 0.0, 0.0, cx, -sx, 0.0, sx, cx);

    if (uForm > 0.01 && length(s) < 1.55) {
        vec3 ro = vec3(0.0, 0.0, 3.2);
        vec3 rd = normalize(vec3(s, -3.2));
        float dist = 1.75;
        bool hit = false;
        for (int i = 0; i < 52; i++) {
            float d = mapPrism(ro + rd * dist, rotM, uForm);
            if (d < 0.0018) {
                hit = true;
                break;
            }
            dist += d * 0.92;
            if (dist > 4.8) break;
        }
        if (hit) {
            vec3 p = ro + rd * dist;
            vec3 n = calcNormal(p, rotM, uForm);
            vec3 rf = refract(rd, n, 0.71);
            vec2 off = (rf.xy - rd.xy) * 1.45;
            // Subtle RGB chromatic dispersion inside the crystal core
            vec3 disp = vec3(
                sky(q + off * 1.12 + 0.07, uTime, uLight, accent).r,
                sky(q + off + 0.07, uTime, uLight, accent).g,
                sky(q + off * 0.86 + 0.07, uTime, uLight, accent).b
            );
            float fr = pow(clamp(1.0 - max(dot(n, -rd), 0.0), 0.0, 1.0), 2.3);
            vec3 rfl = reflect(rd, n);
            float sp1 = pow(max(dot(rfl, normalize(vec3(-0.6, 0.8, 0.52))), 0.0), 28.0);
            float sp2 = pow(max(dot(rfl, normalize(vec3(0.8, -0.35, 0.45))), 0.0), 14.0);
            float k = clamp(0.5 + p.x * 0.78 - p.y * 0.75, 0.0, 1.0);
            vec3 auroraGold = mix(vec3(0.28, 0.84, 0.96), mix(vec3(0.96, 0.84, 0.46), accent, 0.35), k);
            float env = 0.5 + 0.5 * sin(rfl.y * 6.5 + rfl.x * 3.8 + p.y * 4.5 - p.x * 2.8 + uTime * 0.8);

            if (uLight > 0.5) {
                col = mix(disp * vec3(1.0, 0.94, 0.80), auroraGold, 0.58) + env * env * 0.16;
                col = mix(col, vec3(0.56, 0.38, 0.08), fr * 0.68);
            } else {
                col = disp * 0.82 + auroraGold * (0.28 + 0.44 * env * env) + mix(vec3(0.55, 0.92, 0.96), vec3(1.0, 0.84, 0.46), k) * fr * 0.78;
            }
            col += vec3(1.0, 0.98, 0.92) * sp1 * 1.05 + vec3(0.95, 0.86, 0.56) * sp2 * 0.44;
            float sweepDist = (p.x + p.y) * 3.0 - (uTime - 3.9) * 5.0;
            float sweep = exp(-(sweepDist * sweepDist));
            col += sweep * 0.42;
        }
    }

    // Softened core fusion bloom (never clips harshly to flat white)
    vec3 flashCol = uLight > 0.5 ? vec3(1.0, 0.90, 0.62) : vec3(0.84, 0.95, 1.0);
    col += flashCol * uFlash * 0.78 * exp(-dot(s, s) * 2.1);

    float vigStrength = uLight > 0.5 ? 0.04 : 0.22;
    col *= 1.0 - vigStrength * dot(q * 0.45, q * 0.45);
    col = clamp(col, 0.0, 1.0);
    fragColor = vec4(col, 1.0) * qt_Opacity;
}
