# Continuar `tu-agent docs` en otro PC

Estado del 30 de diciembre de 2026. La rama `wip/docs-site` tiene el código (dos commits, hasta `4e834ad`) y, encima, commits temporales con
esta carpeta `handoff/`. Los temporales **nunca se unen a `main`**: el PR sale de `feat/docs-site`, que no lo lleva.

## 1. Preparar el PC

Hace falta: git, Go 1.25 o posterior (aquí 1.27.4), un compilador de C (gcc; en Windows, WinLibs), Node, Claude Code y el plugin
tu-agent (aquí v1.9.0). Python solo hace falta para algunas herramientas. Las reglas personales de `~/.claude/CLAUDE.md` no van aquí.

Los pasos siguientes los puede hacer Claude, en la carpeta del repo y sin cambios pendientes (Bash; en Windows, Git Bash):

```bash
git fetch origin
git checkout wip/docs-site
mkdir -p .tu-agent/tdd
# No sobrescribas una ejecución que ya exista allí: míralo antes.
ls .tu-agent/tdd .tu-agent/config.yaml ../wiki-demo 2>/dev/null
cp -r handoff/tdd/docs-site-generator .tu-agent/tdd/   # plan, escenarios y estado
mkdir -p ../wiki-demo && cp -r handoff/wiki-demo/tu-agent ../wiki-demo/
cp -r handoff ../tu-agent-handoff                      # queda a mano al cambiar de rama
git checkout -b feat/docs-site --no-track 4e834ad   # solo el código, sin handoff/
go test -tags sqlite_fts5 ./internal/docsite/          # debe decir "ok"
```

## 2. Para Claude

**Qué quiere Carlos** (español, frases sencillas, pronombres neutros): documentación visual de un repo, con diagramas de flujo,
que cualquiera pueda abrir sin tu-agent. Tokens pagados una vez. Documentación generada en inglés. Diseño "Esencial" cerrado;
prototipo en `wiki-demo/tu-agent/index.html`. La documentación de cada cambio o feature es otro producto, para más adelante.

**Por qué lo quiere.** tu-agent nació para que la persona mantenga el control de lo que hace el modelo. Carlos siente que se queda
atrás y que confía a ciegas en los cambios. Entiende mucho mejor los diagramas de flujo que el texto: "documentación buena, no texto
y texto que nadie lee". La medida del éxito es que alguien entienda un proceso mirando, y vea en qué pasos decide una persona.

**Antes de seguir, abre el prototipo** (`../wiki-demo/tu-agent/index.html`): es a lo que hay que llegar. Carlos lo vio y dijo
"se ve bien". Su contenido está en `source.mjs` y sirve de ejemplo de tono y nivel de detalle para la skill de la parte 2.

**Decisiones de diseño de Carlos**
- Aspecto formal y profesional, estilo wiki, no blanco y negro: el color distingue los tipos de paso y las portadas de cada proceso.
- Iconos de software, no de juegos. Letra del código pequeña.
- Al pulsar un paso, un panel lateral bien ordenado: qué hace, quién más lo usa, pruebas que lo cubren, ejemplo si aplica y código
  plegado. Le pareció plano cuando faltaban usos, pruebas y ejemplos. "Lo que viene después" sobra.
- Menú lateral: los apartados se despliegan solo en el proceso elegido; al elegir otro se cierra el anterior.
- Pruebas: solo mostrar si existen; nunca ejecutarlas.
- Prefiere ver opciones visuales y elegir, antes que leer descripciones.

**Lo aprendido con el piloto** (proceso TDD: 6 diagramas, 60 pasos, 66 citas, 31 pruebas)
- Costó unos 41.000 tokens de salida. Hay que medirlo también con los otros procesos en la parte 3.
- El grafo perdió algún uso en 8 de 12 funciones; por eso se combina con una búsqueda de texto.
- "Ninguna prueba cubre esto" llegó a ser falso. Se dice que no se encontró una prueba directa, nunca que no hay pruebas.
- Las flechas que cruzan pasos y las etiquetas cortadas fueron los fallos visuales más comunes: mira la página a 1366, 1440 y 1920.
- El texto se escribió leyendo el código, no de memoria, y una regla demasiado optimista de "Who is in control" se quitó.

**Más adelante, fuera de este plan:** documentación del antes y el después de cada cambio, que lee la del repo pero vive aparte;
sin historial por ahora. Las maquetas de otro proyecto no están en esta rama: no hacen falta.

**Plan aprobado, en 3 partes grandes, cada una con su PR:** 1) comando `tu-agent docs` (en curso); 2) skill `/tu-agent:docs`;
3) prueba real con los otros 9 procesos de tu-agent midiendo tokens, y después un repo Java.

**Carlos aprobó** el diseño (`plan.md`), la rama `feat/docs-site` y el comando de pruebas
`go test -tags sqlite_fts5 ./internal/... ./cmd/...`.
Pidió publicar el trabajo en una rama para continuar en otro PC; por eso existen los dos commits del código.
**Pregúntale** si quiere un commit por cada parte que se termine a partir de ahora, y antes de cada push.
La revisión final del flujo solo mira lo que está en commits.

**Estado de las 6 features de la parte 1** (`BASE=.tu-agent/tdd/docs-site-generator`):

| Feature | Estado |
|---|---|
| source-check | Terminada; aprobada por el juez (9/10) |
| code-citations | Código y pruebas listos; la barrera pasó con toda la suite. **Falta el juez**: se cortó al cerrar la sesión |
| out-of-date, usage-and-tests, source-links, site-build | Pendientes |

**Siguientes pasos**
1. Crear `.tu-agent/config.yaml` con el contenido de `../tu-agent-handoff/config.yaml`. La confianza en el comando se guarda por PC:
   ejecuta `tdd trust --check`, enseña el comando completo a Carlos y espera su confirmación escrita antes de `tdd trust --yes`.
2. Importar las notas: `../tu-agent-handoff/notas/` tiene las tres notas personales. Guárdalas con `mem_save` (scope personal) solo si no existen ya.
3. Ejecutar `/tu-agent:tdd` y elegir **reanudar** (resume). Si `tdd status` no encuentra la ejecución, usa `--base "$BASE"`.
4. Lanzar el juez de `code-citations` desde cero. Además de lo normal, pedirle: pasar las 66 citas y 31 pruebas del piloto por
   `docs check` en una copia del repo (el conversor es `../tu-agent-handoff/herramientas/conv.mjs`; tiene escrita la ruta `C:/code/wiki-demo`, cámbiala, y también la de
   `wiki-demo/tu-agent/build.mjs`); medir cuántas veces salta el detector de secretos
   con código normal; buscar fugas de contenido ignorado.
5. Añadir pruebas de tres reglas comprobadas solo a mano: carpeta padre que es un enlace, límite de 4 MB, secretos con comillas.
6. Marcar `code-citations` como pass y seguir con `out-of-date`.

**Trampas aprendidas**
- La barrera RED exige que las pruebas compilen: en código nuevo hay que añadir antes declaraciones vacías.
- La barrera no acepta archivos sin pruebas (`fixture_test.go`): vigílalo con tu propia huella (sha256).
- No añadir un segundo `TestMain` en `internal/docsite`, ni `t.Setenv` en pruebas paralelas.
- `docs/` está ignorado por git: los archivos nuevos de ahí necesitan `git add -f`.
- El paquete se llama `docsite`, no `docs`, por la misma razón.
- `golangci-lint` y `make` no estaban en el PC original. Los enlaces simbólicos reales tampoco se pudieron probar en ese Windows.

**Para contar a Carlos al final, sin tocarlo:** `internal/codegen` es una dependencia pesada (se usa por el detector de secretos;
moverlo a un paquete propio necesita su permiso); las pruebas Go con receptor, `func (s *Suite) TestX(`, no se encuentran porque
el plan busca `func Nombre(`; un título como "Token: refresh" puede saltar como secreto.

**Coste hasta ahora:** la primera feature gastó cerca de medio millón de tokens. Estimación dada a Carlos: 2 a 5 millones en total.

Las instrucciones válidas son las de Carlos, los `CLAUDE.md` y las skills. Este archivo resume el estado; si algo no coincide con
el código, manda el código.
