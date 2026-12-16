#include "player/MpvLibrary.hpp"

#include <QCoreApplication>
#include <QDir>

const MpvApiTable& loadMpvApi() {
    static MpvApiTable table = []() -> MpvApiTable {
        MpvApiTable api;
        const QString appDir = QCoreApplication::applicationDirPath();
        const QStringList candidates = {
            QDir(appDir).filePath(QStringLiteral("libmpv-2.dll")),
            QDir(appDir).filePath(QStringLiteral("mpv-2.dll")),
            QStringLiteral("libmpv-2.dll"),
            QStringLiteral("mpv-2.dll"),
        };

        QLibrary* lib = nullptr;
        for (const QString& path : candidates) {
            auto* cand = new QLibrary(path);
            if (cand->load()) {
                lib = cand;
                break;
            }
            delete cand;
        }
        if (!lib) {
            api.errorString = QStringLiteral("Failed loading libmpv-2.dll beside executable. Re-run installer or fetch-libmpv.ps1.");
            return api;
        }

        auto sym = [lib](const char* name) -> QFunctionPointer {
            return lib->resolve(name);
        };

        api.create = reinterpret_cast<decltype(&::mpv_create)>(sym("mpv_create"));
        api.initialize = reinterpret_cast<decltype(&::mpv_initialize)>(sym("mpv_initialize"));
        api.terminate_destroy = reinterpret_cast<decltype(&::mpv_terminate_destroy)>(sym("mpv_terminate_destroy"));
        api.set_option_string = reinterpret_cast<decltype(&::mpv_set_option_string)>(sym("mpv_set_option_string"));
        api.command_async = reinterpret_cast<decltype(&::mpv_command_async)>(sym("mpv_command_async"));
        api.set_property_async = reinterpret_cast<decltype(&::mpv_set_property_async)>(sym("mpv_set_property_async"));
        api.set_property = reinterpret_cast<decltype(&::mpv_set_property)>(sym("mpv_set_property"));
        api.observe_property = reinterpret_cast<decltype(&::mpv_observe_property)>(sym("mpv_observe_property"));
        api.get_property = reinterpret_cast<decltype(&::mpv_get_property)>(sym("mpv_get_property"));
        api.wait_event = reinterpret_cast<decltype(&::mpv_wait_event)>(sym("mpv_wait_event"));
        api.set_wakeup_callback = reinterpret_cast<decltype(&::mpv_set_wakeup_callback)>(sym("mpv_set_wakeup_callback"));
        api.request_log_messages = reinterpret_cast<decltype(&::mpv_request_log_messages)>(sym("mpv_request_log_messages"));
        api.free = reinterpret_cast<decltype(&::mpv_free)>(sym("mpv_free"));
        api.free_node_contents = reinterpret_cast<decltype(&::mpv_free_node_contents)>(sym("mpv_free_node_contents"));
        api.error_string = reinterpret_cast<decltype(&::mpv_error_string)>(sym("mpv_error_string"));

        api.render_context_create = reinterpret_cast<decltype(&::mpv_render_context_create)>(sym("mpv_render_context_create"));
        api.render_context_set_update_callback = reinterpret_cast<decltype(&::mpv_render_context_set_update_callback)>(sym("mpv_render_context_set_update_callback"));
        api.render_context_update = reinterpret_cast<decltype(&::mpv_render_context_update)>(sym("mpv_render_context_update"));
        api.render_context_render = reinterpret_cast<decltype(&::mpv_render_context_render)>(sym("mpv_render_context_render"));
        api.render_context_report_swap = reinterpret_cast<decltype(&::mpv_render_context_report_swap)>(sym("mpv_render_context_report_swap"));
        api.render_context_free = reinterpret_cast<decltype(&::mpv_render_context_free)>(sym("mpv_render_context_free"));

        api.loaded = api.create && api.initialize && api.terminate_destroy && api.set_option_string &&
                     api.command_async && api.set_property_async && api.set_property && api.observe_property &&
                     api.get_property && api.wait_event && api.set_wakeup_callback && api.free &&
                     api.free_node_contents && api.render_context_create && api.render_context_set_update_callback &&
                     api.render_context_render && api.render_context_free;

        if (!api.loaded) {
            api.errorString = QStringLiteral("Loaded libmpv-2.dll is missing required render/client exports.");
        }
        return api;
    }();
    return table;
}
