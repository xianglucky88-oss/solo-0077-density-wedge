export function status(node) {
    return (text, error = false) => {
        node.textContent = text;
        node.dataset.level = error ? 'error' : 'info';
    };
}
