package desktop

import (
	"fmt"
	"os"
	"strings"

	"github.com/moyuwangzi/tela-workbench/internal/osutil"
)

// The tray menu and notifications follow the system language (the page has its own setting): Chinese,
// Spanish, else English.
var texts = map[string][2]string{ // zh → {en, es}
	"Tela 片场":          {"Tela Studio", "Tela Estudio"},
	"打开 Tela 片场":       {"Open Tela Studio", "Abrir Tela Estudio"},
	"空闲":               {"Idle", "Inactivo"},
	"渲染中 %d 个，排队 %d 个": {"Rendering %d, queued %d", "Renderizando %d, en cola %d"},
	"引擎已加载（占用显存）":      {"Engine loaded (using GPU memory)", "Motor cargado (usa memoria de GPU)"},
	"引擎没有运行":           {"Engine not running", "Motor detenido"},
	"停止引擎（释放显存）":       {"Stop engine (free GPU memory)", "Detener motor (liberar memoria de GPU)"},
	"退出":               {"Quit", "Salir"},
	"中断任务并退出":          {"Stop the jobs and quit", "Interrumpir las tareas y salir"},
	"网页":               {"The page", "La página"},
	"后台任务进程":           {"The background job process", "El proceso de tareas"},
	"已启动":              {"Started", "Iniciado"},
	"已停止":              {"Stopped", "Detenido"},
	"引擎已停止，显存已释放":      {"Engine stopped, GPU memory freed", "Motor detenido, memoria de GPU liberada"},
	"还有 %d 个任务在排队或渲染。等它们做完再退出，或者选「中断任务并退出」。": {"%d job(s) still queued or rendering. Quit when they are done, or choose \"Stop the jobs and quit\".", "Quedan %d tarea(s) en cola o renderizando. Sal cuando terminen, o elige \"Interrumpir las tareas y salir\"."},
	"还有 %d 个任务在排队或渲染，没有停止。":                  {"%d job(s) still queued or rendering: not stopped.", "Quedan %d tarea(s) en cola o renderizando: no se detuvo."},
	"没有启动：%s":            {"Did not start: %s", "No se inició: %s"},
	"%s意外退出，已重新启动":       {"%s exited unexpectedly and was restarted", "%s se cerró inesperadamente y se reinició"},
	"%s反复退出，没有再重启。日志：%s": {"%s keeps exiting, not restarted again. Log: %s", "%s se cierra una y otra vez; no se reinicia más. Registro: %s"},
	"已添加到应用菜单。以后从菜单打开；右键它可以「停止」。": {"Added to the app menu. Open it from there next time; right-click it to Stop.", "Añadido al menú de aplicaciones. Ábrelo desde ahí; clic derecho para Detener."},
	"在浏览器里打开 %s": {"Open %s in a browser", "Abre %s en un navegador"},
	"关闭：在应用菜单里右键 Tela 片场，选「停止」。": {"To close it: right-click Tela Studio in the app menu and choose Stop.", "Para cerrarlo: clic derecho en Tela Estudio en el menú de aplicaciones y elige Detener."},
}

func lang() int {
	for _, v := range append(osutil.UILanguages(), os.Getenv("LANGUAGE")) {
		if v = strings.ToLower(v); v != "" {
			switch {
			case strings.HasPrefix(v, "zh"):
				return -1
			case strings.HasPrefix(v, "es"):
				return 1
			case v == "c" || v == "posix" || strings.HasPrefix(v, "c."):
				continue
			default:
				return 0
			}
		}
	}
	return 0
}

// T translates a Chinese text (a fmt format when args are given).
func T(zh string, args ...any) string {
	s := zh
	if l := lang(); l >= 0 {
		if tr, ok := texts[zh]; ok {
			s = tr[l]
		}
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}
