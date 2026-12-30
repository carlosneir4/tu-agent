# Continuar `tu-agent docs` en otro PC

Estado del 30 de diciembre de 2026. La rama `wip/docs-site` tiene el código (dos commits) y, encima, un commit temporal con esta
carpeta `handoff/`. Ese último commit **nunca se une a `main`**: el PR sale de `feat/docs-site`, que no lo lleva.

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
git checkout -b feat/docs-site --no-track origin/wip/docs-site~1   # solo el código, sin handoff/
go test -tags sqlite_fts5 ./internal/docsite/          # debe decir "ok"
```

## 2. Para Claude

**Qué quiere Carlos** (español, frases sencillas, pronombres neutros): documentación visual de un repo, con diagramas de flujo,
que cualquiera pueda abrir sin tu-agent. Tokens pagados una vez. Documentación generada en inglés. Diseño "Esencial" cerrado;
prototipo en `wiki-demo/tu-agent/index.html`. La documentación de cada cambio o feature es otro producto, para más adelante.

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
