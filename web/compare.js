// Facts and links come from the epic's privacy research (outB): Google's privacy policy and
// location-data page, Google's Search history help page, and OpenAI's privacy policy.
export const services = {
    en: [
        {
            id: "google-out",
            name: "Google Search, signed out",
            collects: "The query, results you view, ads you click, location from your IP address, device and browser details, all tied to a device identifier.",
            uses: "Customising search and ads, even when you are signed out.",
            links: [
                { label: "Google privacy policy", url: "https://policies.google.com/privacy" },
                { label: "Google location data", url: "https://policies.google.com/technologies/location-data?hl=en" },
            ],
        },
        {
            id: "google-in",
            name: "Google Search, signed in",
            collects: "All of the above, saved to your account, plus AI Mode answers, voice recordings and uploaded images.",
            uses: "Personalisation and ads across Google services.",
            links: [
                { label: "Search history help", url: "https://support.google.com/websearch/answer/17024959" },
                { label: "Google privacy policy", url: "https://policies.google.com/privacy" },
            ],
        },
        {
            id: "chatgpt-free",
            name: "ChatGPT, free",
            collects: "Your prompts and files, IP address, device, usage, and for Free and Go users, your ad history and interests.",
            uses: "Training models unless you turn off \"Improve the model\". Temporary chats are kept up to 30 days.",
            links: [{ label: "OpenAI privacy policy", url: "https://openai.com/privacy/" }],
        },
        {
            id: "station",
            name: "This station",
            collects: "While your session is open: your conversation, held in memory. After it ends: counts only (sessions, how long, how many questions, how many personal details we kept out of outgoing searches).",
            uses: "Answering you. The counts tell the library whether the station is useful. Nothing is sold, used for ads, or used to train a model.",
            links: [],
        },
    ],
    es: [
        {
            id: "google-out",
            name: "Búsqueda de Google, sin sesión",
            collects: "La consulta, los resultados que ves, los anuncios en los que haces clic, la ubicación según tu dirección IP, datos del dispositivo y del navegador, todo ligado a un identificador de dispositivo.",
            uses: "Personalizar la búsqueda y los anuncios, incluso sin haber iniciado sesión.",
            links: [
                { label: "Política de privacidad de Google", url: "https://policies.google.com/privacy" },
                { label: "Datos de ubicación de Google", url: "https://policies.google.com/technologies/location-data?hl=es" },
            ],
        },
        {
            id: "google-in",
            name: "Búsqueda de Google, con sesión",
            collects: "Todo lo anterior, guardado en tu cuenta, más las respuestas del Modo IA, grabaciones de voz e imágenes subidas.",
            uses: "Personalización y anuncios en todos los servicios de Google.",
            links: [
                { label: "Ayuda sobre el historial de búsqueda", url: "https://support.google.com/websearch/answer/17024959" },
                { label: "Política de privacidad de Google", url: "https://policies.google.com/privacy" },
            ],
        },
        {
            id: "chatgpt-free",
            name: "ChatGPT, gratis",
            collects: "Tus mensajes y archivos, dirección IP, dispositivo, uso y, para usuarios Free y Go, tu historial de anuncios e intereses.",
            uses: "Entrenar modelos, salvo que desactives «Mejorar el modelo». Los chats temporales se guardan hasta 30 días.",
            links: [{ label: "Política de privacidad de OpenAI", url: "https://openai.com/privacy/" }],
        },
        {
            id: "station",
            name: "Esta estación",
            collects: "Mientras tu sesión está abierta: tu conversación, en memoria. Después de que termina: solo conteos (sesiones, duración, número de preguntas, cuántos datos personales mantuvimos fuera de las búsquedas salientes).",
            uses: "Responderte. Los conteos le dicen a la biblioteca si la estación es útil. No se vende nada, no se usa para anuncios ni para entrenar un modelo.",
            links: [],
        },
    ],
};
